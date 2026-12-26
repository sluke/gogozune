package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gogozune/internal/device"
	"gogozune/internal/model"
	"gogozune/internal/planning"
)

// ExportOptions configures Save to Mac / backup exports.
type ExportOptions struct {
	WriteManifest bool
	FullBackup    bool // requires an empty destination dir and fails if any item is skipped/failed
}

// ExportResult captures the complete outcome of an ExportItems run.
type ExportResult struct {
	Summary       OperationSummary
	ManifestWrote bool
	Incomplete    bool
	Entries       []planning.BackupEntry
}

// ExportItems is the single shared export & backup implementation used by both
// the GUI Store.Export and the CLI gogozune-probe backup command.
// A formal manifest.json is only published atomically (without overwriting) when
// EVERY expected item succeeds, matches size and SHA-256 on disk, and matches the
// exact snapshot track ID set.
func ExportItems(
	ctx context.Context,
	reader device.ReadOnlyClient,
	deviceName string,
	items []model.MediaItem,
	folder string,
	opts ExportOptions,
	onProgress func(itemIndex, itemCount int, p model.TransferProgress),
) ExportResult {
	summary := OperationSummary{Title: "Save to Mac"}
	res := ExportResult{Summary: summary}

	if opts.FullBackup {
		if err := ensureEmptyDir(folder); err != nil {
			res.Incomplete = true
			res.Summary.Failed = append(res.Summary.Failed, Failure{Name: folder, Reason: err.Error()})
			return res
		}
		if opts.WriteManifest {
			if _, err := os.Lstat(filepath.Join(folder, "manifest.json")); err == nil {
				res.Incomplete = true
				res.Summary.Failed = append(res.Summary.Failed, Failure{Name: "manifest.json", Reason: planning.ErrManifestExists.Error()})
				return res
			}
		}
	} else {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			res.Incomplete = true
			res.Summary.Failed = append(res.Summary.Failed, Failure{Name: folder, Reason: err.Error()})
			return res
		}
	}

	conflicts := planning.DetectExportConflicts(items)
	if opts.FullBackup && len(conflicts) > 0 {
		res.Incomplete = true
		for _, c := range conflicts {
			res.Summary.Failed = append(res.Summary.Failed, Failure{
				Name:   c.RelativePath,
				Reason: fmt.Sprintf("filename collision for IDs %v", c.ItemIDs),
			})
		}
		return res
	}

	conflictIDs := make(map[uint32]string)
	for _, c := range conflicts {
		for _, id := range c.ItemIDs[1:] {
			conflictIDs[id] = fmt.Sprintf("filename collision with %s", c.RelativePath)
		}
	}

	expectedIDs := make([]uint32, 0, len(items))
	for _, it := range items {
		expectedIDs = append(expectedIDs, it.ID)
	}

	for i, item := range items {
		if err := ctx.Err(); err != nil {
			for _, rem := range items[i:] {
				res.Summary.NotDone = append(res.Summary.NotDone, rem.Title)
			}
			res.Incomplete = true
			return res
		}
		if reason, collided := conflictIDs[item.ID]; collided {
			res.Summary.Skipped = append(res.Summary.Skipped, fmt.Sprintf("%s (%s)", item.Title, reason))
			res.Incomplete = true
			continue
		}
		rel := planning.ExportRelativePath(item)
		dest := filepath.Join(folder, rel)
		if _, err := os.Lstat(dest); err == nil {
			res.Summary.Skipped = append(res.Summary.Skipped, fmt.Sprintf("%s (already on the Mac)", item.Title))
			res.Incomplete = true
			continue
		}
		dir := filepath.Dir(dest)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			res.Summary.Failed = append(res.Summary.Failed, Failure{Name: item.Title, Reason: err.Error()})
			res.Incomplete = true
			continue
		}
		tmp, err := os.CreateTemp(dir, ".gogozune-*.part")
		if err != nil {
			res.Summary.Failed = append(res.Summary.Failed, Failure{Name: item.Title, Reason: err.Error()})
			res.Incomplete = true
			continue
		}
		partPath := tmp.Name()
		_ = tmp.Close()

		downloadErr := reader.Download(ctx, item.ID, partPath, func(p model.TransferProgress) {
			if onProgress != nil {
				onProgress(i+1, len(items), p)
			}
		})
		if downloadErr != nil {
			_ = os.Remove(partPath)
			res.Summary.Failed = append(res.Summary.Failed, Failure{Name: item.Title, Reason: device.FriendlyMessage(downloadErr)})
			res.Incomplete = true
			if device.IsStuck(downloadErr) {
				for _, rem := range items[i+1:] {
					res.Summary.NotDone = append(res.Summary.NotDone, rem.Title)
				}
				return res
			}
			continue
		}

		info, err := os.Stat(partPath)
		if err != nil || uint64(info.Size()) != item.FileSize {
			_ = os.Remove(partPath)
			res.Summary.Failed = append(res.Summary.Failed, Failure{Name: item.Title, Reason: "The copy was incomplete."})
			res.Incomplete = true
			continue
		}

		sum, err := planning.FileSHA256(partPath)
		if err != nil {
			_ = os.Remove(partPath)
			res.Summary.Failed = append(res.Summary.Failed, Failure{Name: item.Title, Reason: "Checksum failed: " + err.Error()})
			res.Incomplete = true
			continue
		}

		// Publish without overwriting any existing destination file.
		if err := os.Link(partPath, dest); err != nil {
			_ = os.Remove(partPath)
			if errors.Is(err, os.ErrExist) {
				res.Summary.Skipped = append(res.Summary.Skipped, fmt.Sprintf("%s (already on the Mac)", item.Title))
			} else {
				res.Summary.Failed = append(res.Summary.Failed, Failure{Name: item.Title, Reason: err.Error()})
			}
			res.Incomplete = true
			continue
		}
		_ = os.Remove(partPath)

		res.Summary.Succeeded = append(res.Summary.Succeeded, item.Title)
		if opts.WriteManifest {
			res.Entries = append(res.Entries, planning.BackupEntry{
				ID:           item.ID,
				Title:        item.Title,
				Artist:       item.Artist,
				Album:        item.Album,
				TrackNumber:  item.TrackNumber,
				Format:       string(item.Format),
				RelativePath: rel,
				FileSize:     item.FileSize,
				SHA256:       sum,
			})
		}
	}

	if opts.WriteManifest {
		if res.Incomplete || len(res.Summary.Failed) > 0 || len(res.Summary.Skipped) > 0 || len(res.Summary.NotDone) > 0 || len(res.Summary.Uncertain) > 0 {
			res.Incomplete = true
			return res
		}
		if err := planning.VerifyBackupEntries(expectedIDs, res.Entries); err != nil {
			res.Incomplete = true
			res.Summary.Failed = append(res.Summary.Failed, Failure{Name: "manifest.json", Reason: err.Error()})
			return res
		}
		// Re-read every exported file and verify size and SHA-256 before publishing manifest.json.
		if err := planning.VerifyBackupFiles(folder, planning.BackupManifest{Entries: res.Entries}); err != nil {
			res.Incomplete = true
			res.Summary.Failed = append(res.Summary.Failed, Failure{Name: "manifest.json", Reason: err.Error()})
			return res
		}
		if err := planning.WriteBackupManifest(folder, deviceName, res.Entries); err != nil {
			res.Incomplete = true
			res.Summary.Failed = append(res.Summary.Failed, Failure{Name: "manifest.json", Reason: err.Error()})
			return res
		}
		res.ManifestWrote = true
	}

	return res
}

func ensureEmptyDir(dir string) error {
	info, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return os.MkdirAll(dir, 0o755)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("backup directory must be empty: %s", dir)
	}
	return nil
}

// Export saves the selected tracks to folder using the shared ExportItems runner.
// Read-only: never modifies the device or rebuilds the library index.
func (s *Store) Export(ctx context.Context, sel model.Selection, folder string, opts ExportOptions) {
	s.mu.Lock()
	idx := s.index
	reader := s.reader
	snap := s.snapshot
	if idx == nil || reader == nil || snap == nil {
		s.mu.Unlock()
		return
	}
	items := idx.Resolve(sel)
	deviceName := snap.DeviceName
	tok, ok := s.beginOpLocked("Save to Mac", len(items))
	s.mu.Unlock()
	if !ok {
		return
	}
	s.notify()

	// Derive a cancellable child context bridged to CancelAfterCurrentFile.
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Reuse ExportItems directly so GUI and CLI share identical backup semantics.
	res := ExportItems(runCtx, reader, deviceName, items, folder, opts, func(idx1, count int, p model.TransferProgress) {
		s.mu.Lock()
		if s.ownsOpLocked(tok) && s.activity != nil {
			s.activity.FileIndex = idx1
			s.activity.FileCount = count
			if s.activity.CancelRequested {
				cancel()
			}
		}
		s.mu.Unlock()
		s.reportProgressOwned(tok, p)
	})

	if opts.WriteManifest && res.Incomplete {
		res.Summary.Title = "Backup (incomplete)"
	}

	s.finish(ctx, res.Summary, tok, false, false)
}
