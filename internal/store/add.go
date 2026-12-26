package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"gogozune/internal/device"
	"gogozune/internal/local"
	"gogozune/internal/model"
	"gogozune/internal/planning"
)

// FileFingerprint binds a previewed local audio file to its exact size,
// modification time, and SHA-256 checksum.
type FileFingerprint struct {
	Size    uint64
	ModNano int64
	SHA256  string
}

// PlanBinding ties an AddPlan preview to the exact connection generation,
// library version, safety mode, source file fingerprints, and planned album targets.
type PlanBinding struct {
	ConnectionGen    uint64
	LibraryVersion   uint64
	SafetyMode       model.SafetyMode
	FileFingerprints map[string]FileFingerprint
	TargetAlbums     []string
	ExpectedBytes    uint64
}

// AddPreparation holds locally scanned tracks, duplicate analysis, and the
// connection binding captured at preview time.
type AddPreparation struct {
	Songs      []local.Song
	Duplicates []planning.Duplicate
	NonMP3     []string
	Unreadable map[string]string // path -> error message
	Binding    PlanBinding
}

func fingerprintFile(path string) (FileFingerprint, error) {
	info, err := os.Stat(path)
	if err != nil {
		return FileFingerprint{}, err
	}
	sum, err := planning.FileSHA256(path)
	if err != nil {
		return FileFingerprint{}, err
	}
	return FileFingerprint{
		Size:    uint64(info.Size()),
		ModNano: info.ModTime().UnixNano(),
		SHA256:  sum,
	}, nil
}

// PrepareAdd scans paths, parses ID3 tags, records file fingerprints, binds the
// current connection generation & library version, and detects duplicates against
// the current snapshot. Strictly read-only: never touches the device.
func (s *Store) PrepareAdd(paths []string) AddPreparation {
	scan := local.Scan(paths)
	songs := make([]local.Song, 0, len(scan.MP3s))
	unreadable := make(map[string]string)
	fingerprints := make(map[string]FileFingerprint, len(scan.MP3s))
	for _, p := range scan.MP3s {
		song, err := local.ReadTag(p)
		if err != nil {
			unreadable[p] = err.Error()
			continue
		}
		fp, err := fingerprintFile(p)
		if err != nil {
			unreadable[p] = err.Error()
			continue
		}
		fingerprints[p] = fp
		songs = append(songs, song)
	}

	s.mu.Lock()
	var existing []model.MediaItem
	if s.snapshot != nil {
		existing = append([]model.MediaItem(nil), s.snapshot.Items...)
	}
	binding := PlanBinding{
		ConnectionGen:    s.generation,
		LibraryVersion:   s.libraryVersion,
		SafetyMode:       s.safetyMode,
		FileFingerprints: fingerprints,
	}
	s.mu.Unlock()

	return AddPreparation{
		Songs:      songs,
		Duplicates: planning.FindDuplicates(songs, existing),
		NonMP3:     scan.Skipped,
		Unreadable: unreadable,
		Binding:    binding,
	}
}

// ValidatePlanBinding checks that binding still matches the active connection
// generation, library version, and ready state.
func (s *Store) ValidatePlanBinding(binding PlanBinding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.phase != PhaseReady || s.snapshot == nil {
		return device.ErrNoDevice
	}
	if s.rescanRequired {
		return device.ErrRescanRequired
	}
	if binding.ConnectionGen == 0 || binding.ConnectionGen != s.generation {
		return fmt.Errorf("plan preview expired after device reconnect or detach; generate a new preview")
	}
	if binding.LibraryVersion != s.libraryVersion {
		return fmt.Errorf("library changed since preview was created; generate a new preview")
	}
	return nil
}

// PlanAdd creates an AddPlan enforcing the current SafetyMode.
func (s *Store) PlanAdd(prep AddPreparation, choices map[string]planning.DuplicateChoice) (planning.AddPlan, error) {
	s.mu.Lock()
	var freeBytes uint64
	if s.snapshot != nil {
		freeBytes = s.snapshot.Storage.FreeBytes
	}
	allowOverwrite := s.allowFullManage && s.safetyMode.CanOverwrite()
	s.mu.Unlock()
	return planning.PlanAdd(prep.Songs, prep.Duplicates, choices, freeBytes, allowOverwrite)
}

// PreviewAdd builds a pre-write summary of an AddPlan, including planned album
// and cover art actions.
func (s *Store) PreviewAdd(plan planning.AddPlan, prep AddPreparation) planning.PlanPreview {
	s.mu.Lock()
	var albums []model.AlbumObject
	var freeBytes uint64
	if s.snapshot != nil {
		albums = append([]model.AlbumObject(nil), s.snapshot.Albums...)
		freeBytes = s.snapshot.Storage.FreeBytes
	}
	s.mu.Unlock()
	return planning.BuildPlanPreview(plan, albums, len(prep.NonMP3), len(prep.Unreadable), freeBytes)
}

// Add executes an AddPlan against the current connection using its recorded binding.
// Refuses to mutate when preconditions fail, and aborts immediately on any uncertain outcome.
func (s *Store) Add(ctx context.Context, plan planning.AddPlan, prep AddPreparation) {
	ack := WriteConfirmation{
		TargetConfirmed:     true,
		Firmware33Confirmed: true,
		BackupConfirmed:     true,
		PowerConfirmed:      true,
	}
	s.AddBound(ctx, plan, prep, prep.Binding, ack)
}

// AddBound executes a confirmed AddPlan strictly bound to binding and ack.
// Add-Only execution uses only the narrow device.AddTrackClient interface.
func (s *Store) AddBound(ctx context.Context, plan planning.AddPlan, prep AddPreparation, binding PlanBinding, ack WriteConfirmation) {
	if !ack.AllConfirmed() {
		s.publishErrorSummary("Add to Zune", "Explicit confirmation of target model, firmware 3.3, power, and backup is required.")
		return
	}

	s.mu.Lock()
	if err := s.validateWritePreconditionsLocked(false); err != nil {
		s.mu.Unlock()
		s.publishErrorSummary("Add to Zune", device.FriendlyMessage(err))
		return
	}
	mode := s.safetyMode
	if !mode.CanAddTrack() {
		s.mu.Unlock()
		s.publishErrorSummary("Add to Zune", "Device is in Read-Only mode.")
		return
	}
	if binding.ConnectionGen == 0 || binding.ConnectionGen != s.generation {
		s.mu.Unlock()
		s.publishErrorSummary("Add to Zune", "Plan preview belongs to a previous connection. Reconnect and generate a new preview.")
		return
	}
	if binding.LibraryVersion != s.libraryVersion {
		s.mu.Unlock()
		s.publishErrorSummary("Add to Zune", "Library changed after the preview was created. Generate a new preview.")
		return
	}
	adder := s.adder
	writer := s.writer
	allowFull := s.allowFullManage
	freeBytes := s.snapshot.Storage.FreeBytes
	existingSnapshot := append([]model.MediaItem(nil), s.snapshot.Items...)
	tok, ok := s.beginOpLocked("Add to Zune", len(plan.Steps))
	s.mu.Unlock()
	if !ok {
		return
	}
	s.notify()

	// Re-check latest free space with the mandatory 10 MiB safety margin.
	var neededBytes uint64
	for _, st := range plan.Steps {
		if st.Replacing != nil && (!allowFull || !mode.CanOverwrite()) {
			continue
		}
		neededBytes += st.Song.FileSize
	}
	if neededBytes > 0 && neededBytes+planning.SpaceMarginBytes > freeBytes {
		sum := OperationSummary{
			Title:  "Add to Zune",
			Failed: []Failure{{Name: "Space", Reason: fmt.Sprintf("Not enough free space on your Zune: needs %s (including 10 MB margin), %s free.", planning.FormatBytes(neededBytes+planning.SpaceMarginBytes), planning.FormatBytes(freeBytes))}},
		}
		s.finish(ctx, sum, tok, false, false)
		return
	}

	// Build a lookup of existing duplicate keys right before writing so duplicates are skipped.
	existingKeys := make(map[planning.DuplicateKey]struct{}, len(existingSnapshot))
	for _, it := range existingSnapshot {
		existingKeys[planning.NewDuplicateKey(it.Artist, it.Album, it.Title)] = struct{}{}
	}

	var artFailures []Failure

	run := runOpLoop(s, tok, "Add to Zune", true, plan.Steps, func(st planning.AddStep) string { return st.Song.Title }, func(tok opToken, step planning.AddStep) stepResult {
		song := step.Song

		if step.Replacing != nil && (!allowFull || !mode.CanOverwrite()) {
			return stepResult{kind: resSkipped, reason: fmt.Sprintf("%s (overwrite disabled in %s mode)", song.Title, mode)}
		}

		// Verify source file fingerprint hasn't changed since preview.
		if expectedFP, hasFP := binding.FileFingerprints[song.Path]; hasFP {
			curFP, err := fingerprintFile(song.Path)
			if err != nil {
				return stepResult{kind: resFailed, reason: "Source file unreadable before send: " + err.Error()}
			}
			if curFP.Size != expectedFP.Size || curFP.SHA256 != expectedFP.SHA256 {
				return stepResult{kind: resFailed, reason: "Source file changed after preview; regenerate preview before copying."}
			}
		}

		// Re-check duplicate right before send (Add-Only never overwrites).
		if step.Replacing == nil {
			key := planning.NewDuplicateKey(song.Artist, song.Album, song.Title)
			if _, dup := existingKeys[key]; dup {
				return stepResult{kind: resSkipped, reason: fmt.Sprintf("%s (already on the Zune)", song.Title)}
			}
		}

		if plan.OverwriteMode == planning.DeleteThenUpload && step.Replacing != nil {
			if writer == nil || !allowFull || !mode.CanOverwrite() {
				return stepResult{kind: resSkipped, reason: fmt.Sprintf("%s (overwrite disabled)", song.Title)}
			}
			removed, err := s.removeOldCopy(ctx, tok, *step.Replacing, writer)
			if err != nil {
				return stepResult{
					kind:   resUncertain,
					stuck:  device.IsStuck(err),
					reason: "Couldn't confirm removal of existing copy; reconnect and rescan.",
				}
			}
			if !removed {
				return stepResult{kind: resFailed, reason: "Couldn't remove the copy already on the Zune, so this wasn't copied."}
			}
		}

		// Verify session ownership immediately before sending.
		s.mu.Lock()
		stillOwned := s.ownsOpLocked(tok) && !s.rescanRequired && s.phase == PhaseReady
		s.mu.Unlock()
		if !stillOwned {
			return stepResult{kind: resUncertain, reason: unpluggedMessage}
		}

		// Track add executes ONLY through the narrow AddTrackClient interface.
		item, err := adder.SendSong(ctx, song, func(p model.TransferProgress) {
			s.reportProgressOwned(tok, p)
		})
		if err != nil {
			return stepResult{
				kind:   resUncertain,
				stuck:  device.IsStuck(err),
				reason: device.FriendlyMessage(err) + " Reconnect and rescan before retrying.",
				pending: &PendingWrite{
					Title:  song.Title,
					Artist: song.Artist,
					Album:  song.Album,
					Reason: device.FriendlyMessage(err),
				},
			}
		}

		// Track existence verification (uses ReadOnlyClient.ObjectExists).
		exists, err := adder.ObjectExists(ctx, item.ID)
		if err != nil {
			return stepResult{
				kind:   resUncertain,
				stuck:  device.IsStuck(err),
				reason: "Sent, but couldn't verify on the Zune. Reconnect and rescan.",
				pending: &PendingWrite{
					Title:  song.Title,
					Artist: song.Artist,
					Album:  song.Album,
					ItemID: item.ID,
					Reason: "exists check failed after SendSong",
				},
			}
		}
		if !exists {
			return stepResult{
				kind:   resUncertain,
				reason: "The Zune didn't confirm the copy. Reconnect and rescan.",
				pending: &PendingWrite{
					Title:  song.Title,
					Artist: song.Artist,
					Album:  song.Album,
					ItemID: item.ID,
					Reason: "object not found immediately after SendSong",
				},
			}
		}
		s.addItemOwned(tok, item)
		existingKeys[planning.NewDuplicateKey(song.Artist, song.Album, song.Title)] = struct{}{}

		// Read current albums under ownership check; preserve all existing references.
		s.mu.Lock()
		if !s.ownsOpLocked(tok) || s.snapshot == nil {
			s.mu.Unlock()
			return stepResult{
				kind:   resUncertain,
				reason: unpluggedMessage,
				pending: &PendingWrite{
					Title:  song.Title,
					Artist: song.Artist,
					Album:  song.Album,
					ItemID: item.ID,
					Reason: "detached after audio upload, before album link",
				},
			}
		}
		albums := append([]model.AlbumObject(nil), s.snapshot.Albums...)
		s.mu.Unlock()

		target := planning.AlbumTargetFor(song, albums)
		if target.Existing != nil {
			origIDs := target.Existing.ItemIDs
			album := *target.Existing
			album.ItemIDs = append(append([]uint32(nil), origIDs...), item.ID)
			if !preservesAllIDs(origIDs, album.ItemIDs) {
				return stepResult{
					kind:   resUncertain,
					reason: "Refused album update that would drop existing track references.",
					pending: &PendingWrite{
						Title:  song.Title,
						Artist: song.Artist,
						Album:  song.Album,
						ItemID: item.ID,
						Reason: "album reference invariant check failed",
					},
				}
			}
			if err := adder.UpdateAlbum(ctx, album); err != nil {
				return stepResult{
					kind:   resUncertain,
					stuck:  device.IsStuck(err),
					reason: "Copied, but couldn't add it to its album: " + device.FriendlyMessage(err),
					pending: &PendingWrite{
						Title:  song.Title,
						Artist: song.Artist,
						Album:  song.Album,
						ItemID: item.ID,
						Reason: "audio uploaded, UpdateAlbum failed: " + device.FriendlyMessage(err),
					},
				}
			}
			s.storeAlbumOwned(tok, album)
		} else {
			album, err := adder.CreateAlbum(ctx, target.Name, target.Artist, []uint32{item.ID})
			if err != nil {
				return stepResult{
					kind:   resUncertain,
					stuck:  device.IsStuck(err),
					reason: "Copied, but couldn't create its album: " + device.FriendlyMessage(err),
					pending: &PendingWrite{
						Title:  song.Title,
						Artist: song.Artist,
						Album:  song.Album,
						ItemID: item.ID,
						Reason: "audio uploaded, CreateAlbum failed: " + device.FriendlyMessage(err),
					},
				}
			}
			s.storeAlbumOwned(tok, album)
			if art, ok := albumArtFor(song); ok {
				if err := adder.SetAlbumArt(ctx, album.ID, art); err != nil {
					if device.IsStuck(err) {
						return stepResult{
							kind:   resUncertain,
							stuck:  true,
							reason: "Copied, but setting album art timed out: " + device.FriendlyMessage(err),
							pending: &PendingWrite{
								Title:  song.Title,
								Artist: song.Artist,
								Album:  song.Album,
								ItemID: item.ID,
								Reason: "audio and album created, SetAlbumArt timed out",
							},
						}
					}
					artFailures = append(artFailures, Failure{
						Name:   target.Name + " (art)",
						Reason: device.FriendlyMessage(err),
					})
				}
			}
		}

		if plan.OverwriteMode == planning.UploadThenDelete && step.Replacing != nil {
			if writer == nil || !allowFull || !mode.CanOverwrite() {
				return stepResult{kind: resFailed, reason: "Copied, but overwriting old copy is disabled."}
			}
			removed, err := s.removeOldCopy(ctx, tok, *step.Replacing, writer)
			if err != nil {
				return stepResult{
					kind:   resUncertain,
					stuck:  device.IsStuck(err),
					reason: "Copied, but couldn't confirm removal of the old copy.",
				}
			}
			if !removed {
				return stepResult{kind: resFailed, reason: "Copied, but the old copy couldn't be removed."}
			}
		}

		return stepResult{kind: resSucceeded}
	})
	if run == nil {
		return
	}

	summary := run.summary
	var skipped []string
	for _, dup := range plan.SkippedDuplicates {
		skipped = append(skipped, fmt.Sprintf("%s (already on the Zune)", dup.Title))
	}
	for _, b := range plan.SkippedInBatch {
		skipped = append(skipped, fmt.Sprintf("%s (picked twice)", b.Title))
	}
	for _, p := range prep.NonMP3 {
		skipped = append(skipped, fmt.Sprintf("%s (not an MP3)", filepath.Base(p)))
	}
	unreadPaths := make([]string, 0, len(prep.Unreadable))
	for p := range prep.Unreadable {
		unreadPaths = append(unreadPaths, p)
	}
	sort.Strings(unreadPaths)
	for _, p := range unreadPaths {
		skipped = append(skipped, fmt.Sprintf("%s (couldn't read it: %s)", filepath.Base(p), prep.Unreadable[p]))
	}
	summary.Skipped = append(skipped, summary.Skipped...)
	summary.Failed = append(summary.Failed, artFailures...)

	s.finish(ctx, summary, run.token, !run.aborted, true)
}

func preservesAllIDs(orig, updated []uint32) bool {
	present := make(map[uint32]struct{}, len(updated))
	for _, id := range updated {
		present[id] = struct{}{}
	}
	for _, id := range orig {
		if _, ok := present[id]; !ok {
			return false
		}
	}
	return true
}

func (s *Store) removeOldCopy(ctx context.Context, tok opToken, old model.MediaItem, writer device.WritableClient) (bool, error) {
	s.mu.Lock()
	var holders []model.AlbumObject
	if s.ownsOpLocked(tok) && s.snapshot != nil {
		for _, a := range s.snapshot.Albums {
			for _, id := range a.ItemIDs {
				if id == old.ID {
					holders = append(holders, a)
					break
				}
			}
		}
	}
	s.mu.Unlock()

	if err := writer.DeleteObject(ctx, old.ID); err != nil {
		return false, err
	}
	exists, err := writer.ObjectExists(ctx, old.ID)
	if err != nil {
		return false, err
	}
	if exists {
		return false, nil
	}
	s.removeItemOwned(tok, old.ID)

	for _, album := range holders {
		s.mu.Lock()
		if !s.ownsOpLocked(tok) {
			s.mu.Unlock()
			return true, nil
		}
		empty := s.albumIsEmptyLocked(album.ItemIDs)
		s.mu.Unlock()
		if !empty {
			continue
		}
		if err := writer.DeleteObject(ctx, album.ID); err != nil {
			if device.IsStuck(err) {
				return true, err
			}
			continue
		}
		still, err := writer.ObjectExists(ctx, album.ID)
		if err != nil {
			if device.IsStuck(err) {
				return true, err
			}
			continue
		}
		if !still {
			s.removeAlbumOwned(tok, album.ID)
		}
	}
	return true, nil
}

func albumArtFor(song local.Song) (local.AlbumArt, bool) {
	data := song.EmbeddedArtwork
	if len(data) == 0 {
		if cover := local.CoverImage(song.Path); cover != "" {
			if b, err := os.ReadFile(cover); err == nil {
				data = b
			}
		}
	}
	if len(data) == 0 {
		return local.AlbumArt{}, false
	}
	return local.ZuneAlbumArt(data)
}
