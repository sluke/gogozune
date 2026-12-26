package planning

import (
	"fmt"
	"sort"

	"gogozune/internal/library"
	"gogozune/internal/local"
	"gogozune/internal/model"
)

// SpaceMarginBytes is the safety buffer kept free on the Zune beyond incoming files.
const SpaceMarginBytes uint64 = 10 * 1024 * 1024

// OverwriteMode specifies whether new tracks upload before old ones are deleted.
type OverwriteMode int

const (
	UploadThenDelete OverwriteMode = iota
	DeleteThenUpload
)

func (m OverwriteMode) String() string {
	if m == DeleteThenUpload {
		return "deleteThenUpload"
	}
	return "uploadThenDelete"
}

// AddStep is one planned copy (and optional replacement) onto the device.
type AddStep struct {
	Song      local.Song
	Replacing *model.MediaItem // non-nil only when overwriting in FullManage mode
}

// AddPlan describes the validated execution plan for adding tracks.
type AddPlan struct {
	Steps             []AddStep
	SkippedDuplicates []local.Song
	SkippedInBatch    []local.Song
	OverwriteMode     OverwriteMode
	IncomingBytes     uint64
	ReplacedBytes     uint64
	PeakRequiredBytes uint64 // high-water mark beyond SpaceMarginBytes
}

// SpaceError reports insufficient storage space for the plan.
type SpaceError struct {
	NeededBytes    uint64
	AvailableBytes uint64
}

func (e *SpaceError) Error() string {
	return fmt.Sprintf("not enough space on your Zune: needs %s, %s free",
		FormatBytes(e.NeededBytes), FormatBytes(e.AvailableBytes))
}

// AlbumTarget describes whether a song joins an existing album object or creates a new one.
type AlbumTarget struct {
	Existing *model.AlbumObject
	Name     string
	Artist   string
}

// PlanAdd builds a safe AddPlan with step-by-step high-water-mark space simulation.
// When mode is UploadThenDelete, steps that net-free space can be run earlier if
// overwriting, ensuring every intermediate upload keeps >= incoming + SpaceMarginBytes free.
func PlanAdd(songs []local.Song, duplicates []Duplicate, choices map[string]DuplicateChoice,
	freeBytes uint64, allowOverwrite bool) (AddPlan, error) {

	existingByPath := make(map[string]model.MediaItem, len(duplicates))
	for _, dup := range duplicates {
		if len(dup.Existing) > 0 {
			if _, exists := existingByPath[dup.Incoming.Path]; !exists {
				existingByPath[dup.Incoming.Path] = dup.Existing[0]
			}
		}
	}

	seen := make(map[DuplicateKey]struct{})
	var steps []AddStep
	var skippedDuplicates, skippedInBatch []local.Song

	for _, song := range songs {
		k := NewDuplicateKey(song.Artist, song.Album, song.Title)
		if _, dupInBatch := seen[k]; dupInBatch {
			skippedInBatch = append(skippedInBatch, song)
			continue
		}
		seen[k] = struct{}{}

		if existing, isDup := existingByPath[song.Path]; isDup {
			if allowOverwrite && choices[song.Path] == DuplicateChoice(ChoiceOverwrite) {
				copyItem := existing
				steps = append(steps, AddStep{Song: song, Replacing: &copyItem})
			} else {
				skippedDuplicates = append(skippedDuplicates, song)
			}
		} else {
			steps = append(steps, AddStep{Song: song})
		}
	}

	var incomingBytes, replacedBytes uint64
	for _, st := range steps {
		incomingBytes += st.Song.FileSize
		if st.Replacing != nil {
			replacedBytes += st.Replacing.FileSize
		}
	}

	// Empty plan needs no extra space.
	if len(steps) == 0 {
		return AddPlan{
			Steps:             steps,
			SkippedDuplicates: skippedDuplicates,
			SkippedInBatch:    skippedInBatch,
			OverwriteMode:     UploadThenDelete,
		}, nil
	}

	// Optimize overwrite order for uploadThenDelete: run replacements that free
	// the most net space first so peak intermediate usage stays as low as possible.
	ordered := append([]AddStep(nil), steps...)
	hasReplacements := replacedBytes > 0
	if hasReplacements {
		sort.SliceStable(ordered, func(i, j int) bool {
			di := netDelta(ordered[i])
			dj := netDelta(ordered[j])
			return di < dj
		})
	}

	if peak, ok := simulatePeak(ordered, freeBytes, UploadThenDelete); ok {
		return AddPlan{
			Steps:             ordered,
			SkippedDuplicates: skippedDuplicates,
			SkippedInBatch:    skippedInBatch,
			OverwriteMode:     UploadThenDelete,
			IncomingBytes:     incomingBytes,
			ReplacedBytes:     replacedBytes,
			PeakRequiredBytes: peak,
		}, nil
	}

	// Fall back to deleteThenUpload only when replacements exist.
	if hasReplacements {
		if peak, ok := simulatePeak(ordered, freeBytes, DeleteThenUpload); ok {
			return AddPlan{
				Steps:             ordered,
				SkippedDuplicates: skippedDuplicates,
				SkippedInBatch:    skippedInBatch,
				OverwriteMode:     DeleteThenUpload,
				IncomingBytes:     incomingBytes,
				ReplacedBytes:     replacedBytes,
				PeakRequiredBytes: peak,
			}, nil
		}
	}

	// Report peak requirement for uploadThenDelete (or net if higher).
	peak, _ := simulatePeak(ordered, freeBytes, UploadThenDelete)
	needed := peak + SpaceMarginBytes
	if incomingBytes+SpaceMarginBytes > needed && !hasReplacements {
		needed = incomingBytes + SpaceMarginBytes
	}
	return AddPlan{}, &SpaceError{
		NeededBytes:    needed,
		AvailableBytes: freeBytes,
	}
}

func netDelta(st AddStep) int64 {
	var rep int64
	if st.Replacing != nil {
		rep = int64(st.Replacing.FileSize)
	}
	return int64(st.Song.FileSize) - rep
}

// simulatePeak walks every step in order and tracks the maximum bytes used above
// starting free space. Returns (peakUsed, fitsWithMargin).
func simulatePeak(steps []AddStep, startFree uint64, mode OverwriteMode) (uint64, bool) {
	free := int64(startFree)
	margin := int64(SpaceMarginBytes)
	var peakUsed int64
	start := int64(startFree)

	for _, st := range steps {
		if mode == DeleteThenUpload && st.Replacing != nil {
			free += int64(st.Replacing.FileSize)
		}
		free -= int64(st.Song.FileSize)
		if free < margin {
			needed := start - free
			if needed > peakUsed {
				peakUsed = needed
			}
			// Continue to compute true peak requirement.
		} else {
			used := start - free
			if used > peakUsed {
				peakUsed = used
			}
		}
		if mode == UploadThenDelete && st.Replacing != nil {
			free += int64(st.Replacing.FileSize)
		}
	}

	if peakUsed < 0 {
		peakUsed = 0
	}
	fits := uint64(peakUsed)+SpaceMarginBytes <= startFree
	return uint64(peakUsed), fits
}

// AlbumTargetFor finds an existing album object matching album name and album artist,
// or returns the metadata for creating a new album object.
func AlbumTargetFor(song local.Song, albums []model.AlbumObject) AlbumTarget {
	nameKey := library.NormalizeKey(song.Album)
	artistKey := library.NormalizeKey(song.EffectiveAlbumArtist())
	for i := range albums {
		if library.NormalizeKey(albums[i].Name) == nameKey &&
			library.NormalizeKey(albums[i].Artist) == artistKey {
			cp := albums[i]
			return AlbumTarget{Existing: &cp}
		}
	}
	return AlbumTarget{
		Name:   library.NormalizeNFC(song.Album),
		Artist: library.NormalizeNFC(song.EffectiveAlbumArtist()),
	}
}

// PlanPreview summarizes an AddPlan before execution so the user can review and confirm.
type PlanPreview struct {
	NewSongs          int
	ReplaceSongs      int
	SkippedDuplicates int
	SkippedInBatch    int
	SkippedNonMP3     int
	SkippedUnreadable int
	NewAlbums         []string
	AppendAlbums      []string
	AlbumArtAlbums    []string
	IncomingBytes     uint64
	PeakRequiredBytes uint64
	FreeBytesBefore   uint64
	OverwriteMode     OverwriteMode
}

// BuildPlanPreview produces a structured pre-write preview of the plan.
func BuildPlanPreview(plan AddPlan, existingAlbums []model.AlbumObject, nonMP3, unreadable int, freeBytes uint64) PlanPreview {
	p := PlanPreview{
		SkippedDuplicates: len(plan.SkippedDuplicates),
		SkippedInBatch:    len(plan.SkippedInBatch),
		SkippedNonMP3:     nonMP3,
		SkippedUnreadable: unreadable,
		IncomingBytes:     plan.IncomingBytes,
		PeakRequiredBytes: plan.PeakRequiredBytes,
		FreeBytesBefore:   freeBytes,
		OverwriteMode:     plan.OverwriteMode,
	}
	newSet := make(map[string]struct{})
	appendSet := make(map[string]struct{})
	artSet := make(map[string]struct{})
	for _, st := range plan.Steps {
		if st.Replacing != nil {
			p.ReplaceSongs++
		} else {
			p.NewSongs++
		}
		target := AlbumTargetFor(st.Song, existingAlbums)
		if target.Existing != nil {
			label := target.Existing.Name
			if label == "" {
				label = library.UnknownAlbum
			}
			appendSet[label] = struct{}{}
		} else {
			label := target.Name
			if label == "" {
				label = library.UnknownAlbum
			}
			newSet[label] = struct{}{}
			if len(st.Song.EmbeddedArtwork) > 0 || local.CoverImage(st.Song.Path) != "" {
				artSet[label] = struct{}{}
			}
		}
	}
	for k := range newSet {
		p.NewAlbums = append(p.NewAlbums, k)
	}
	for k := range appendSet {
		p.AppendAlbums = append(p.AppendAlbums, k)
	}
	for k := range artSet {
		p.AlbumArtAlbums = append(p.AlbumArtAlbums, k)
	}
	sort.Strings(p.NewAlbums)
	sort.Strings(p.AppendAlbums)
	sort.Strings(p.AlbumArtAlbums)
	return p
}
