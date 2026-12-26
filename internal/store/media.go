package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gogozune/internal/device"
	"gogozune/internal/local"
	"gogozune/internal/model"
)

// AddPictures prepares local JPEG/PNG files (EXIF orientation + scale <= 640px JPEG)
// and uploads them to the Zune Pictures library. Disabled in Read-Only and Add-Only modes.
func (s *Store) AddPictures(ctx context.Context, paths []string) {
	s.mu.Lock()
	if !s.allowFullManage || !s.safetyMode.CanAddMedia() || s.validateWritePreconditionsLocked(true) != nil {
		s.mu.Unlock()
		s.publishErrorSummary("Add Photos", "Adding photos is disabled in Read-Only and Add-Only modes.")
		return
	}
	writer := s.writer
	remainingFree := s.snapshot.Storage.FreeBytes
	existing := make(map[string]uint64, len(s.snapshot.Pictures))
	for _, p := range s.snapshot.Pictures {
		existing[strings.ToLower(p.FileName)] = p.FileSize
	}
	s.mu.Unlock()

	if writer == nil {
		s.publishErrorSummary("Add Photos", "Device connection is read-only.")
		return
	}

	tmpDir, err := os.MkdirTemp("", "gogozune-pics-")
	if err != nil {
		s.publishErrorSummary("Add Photos", err.Error())
		return
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	run := performOp(s, "Add Photos", true, paths, func(p string) string { return filepath.Base(p) }, func(tok opToken, src string) stepResult {
		if !local.IsSupportedPicture(src) {
			return stepResult{kind: resSkipped, reason: fmt.Sprintf("%s (unsupported image format)", filepath.Base(src))}
		}
		outName := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src)) + ".jpg"
		outPath := filepath.Join(tmpDir, outName)
		_, _, sz, err := local.PrepareZunePicture(src, outPath, local.Zune30PictureMaxSide)
		if err != nil {
			return stepResult{kind: resFailed, reason: err.Error()}
		}
		key := strings.ToLower(outName)
		if prevSize, dup := existing[key]; dup && prevSize == sz {
			return stepResult{kind: resSkipped, reason: fmt.Sprintf("%s (already on Zune)", outName)}
		}
		if remainingFree > 0 && sz > remainingFree {
			return stepResult{kind: resFailed, reason: fmt.Sprintf("%s needs %d bytes, only %d bytes free", outName, sz, remainingFree)}
		}
		mf, err := writer.SendPicture(ctx, outPath, func(p model.TransferProgress) {
			s.reportProgressOwned(tok, p)
		})
		if err != nil {
			return stepResult{
				kind:   resUncertain,
				stuck:  device.IsStuck(err),
				reason: device.FriendlyMessage(err) + " Reconnect and rescan before retrying.",
			}
		}
		exists, err := writer.ObjectExists(ctx, mf.ID)
		if err != nil || !exists {
			return stepResult{
				kind:   resUncertain,
				stuck:  device.IsStuck(err),
				reason: "Sent, but couldn't verify on the Zune. Reconnect and rescan.",
			}
		}
		existing[key] = mf.FileSize
		if remainingFree >= mf.FileSize {
			remainingFree -= mf.FileSize
		} else {
			remainingFree = 0
		}
		s.mu.Lock()
		if s.ownsOpLocked(tok) && s.snapshot != nil {
			s.snapshot.Pictures = append(s.snapshot.Pictures, mf)
			s.snapshotDirty = true
		}
		s.mu.Unlock()
		return stepResult{kind: resSucceeded}
	})
	if run == nil {
		return
	}
	s.finish(ctx, run.summary, run.token, !run.aborted, false)
}

// AddVideos uploads local WMV/MP4/M4V files directly to the Zune Videos library
// without transcoding. Disabled in Read-Only and Add-Only modes.
func (s *Store) AddVideos(ctx context.Context, paths []string) {
	s.mu.Lock()
	if !s.allowFullManage || !s.safetyMode.CanAddMedia() || s.validateWritePreconditionsLocked(true) != nil {
		s.mu.Unlock()
		s.publishErrorSummary("Add Videos", "Adding videos is disabled in Read-Only and Add-Only modes.")
		return
	}
	writer := s.writer
	remainingFree := s.snapshot.Storage.FreeBytes
	existing := make(map[string]uint64, len(s.snapshot.Videos))
	for _, v := range s.snapshot.Videos {
		existing[strings.ToLower(v.FileName)] = v.FileSize
	}
	s.mu.Unlock()

	if writer == nil {
		s.publishErrorSummary("Add Videos", "Device connection is read-only.")
		return
	}

	run := performOp(s, "Add Videos", true, paths, func(p string) string { return filepath.Base(p) }, func(tok opToken, src string) stepResult {
		name := filepath.Base(src)
		if !local.IsSupportedVideo(src) {
			return stepResult{kind: resSkipped, reason: fmt.Sprintf("%s (unsupported format; supports .wmv, .mp4, .m4v without transcoding)", name)}
		}
		info, err := os.Stat(src)
		if err != nil {
			return stepResult{kind: resFailed, reason: err.Error()}
		}
		if info.IsDir() {
			return stepResult{kind: resSkipped, reason: fmt.Sprintf("%s (folder skipped)", name)}
		}
		sz := uint64(info.Size())
		key := strings.ToLower(name)
		if prevSize, dup := existing[key]; dup && prevSize == sz {
			return stepResult{kind: resSkipped, reason: fmt.Sprintf("%s (already on Zune)", name)}
		}
		if remainingFree > 0 && sz > remainingFree {
			return stepResult{kind: resFailed, reason: fmt.Sprintf("%s needs %d bytes, only %d bytes free", name, sz, remainingFree)}
		}
		mf, err := writer.SendVideo(ctx, src, func(p model.TransferProgress) {
			s.reportProgressOwned(tok, p)
		})
		if err != nil {
			return stepResult{
				kind:   resUncertain,
				stuck:  device.IsStuck(err),
				reason: device.FriendlyMessage(err) + " Reconnect and rescan before retrying.",
			}
		}
		exists, err := writer.ObjectExists(ctx, mf.ID)
		if err != nil || !exists {
			return stepResult{
				kind:   resUncertain,
				stuck:  device.IsStuck(err),
				reason: "Sent, but couldn't verify on the Zune. Reconnect and rescan.",
			}
		}
		existing[key] = mf.FileSize
		if remainingFree >= mf.FileSize {
			remainingFree -= mf.FileSize
		} else {
			remainingFree = 0
		}
		s.mu.Lock()
		if s.ownsOpLocked(tok) && s.snapshot != nil {
			s.snapshot.Videos = append(s.snapshot.Videos, mf)
			s.snapshotDirty = true
		}
		s.mu.Unlock()
		return stepResult{kind: resSucceeded}
	})
	if run == nil {
		return
	}
	s.finish(ctx, run.summary, run.token, !run.aborted, false)
}

// ExportMediaFile saves a picture or video from the Zune to folder (read-only).
func (s *Store) ExportMediaFile(ctx context.Context, mf model.MediaFile, folder string) {
	s.mu.Lock()
	reader := s.reader
	s.mu.Unlock()
	if reader == nil {
		return
	}

	run := performOp(s, "Save to Mac", false, []model.MediaFile{mf}, func(f model.MediaFile) string { return f.FileName }, func(tok opToken, f model.MediaFile) stepResult {
		dest := filepath.Join(folder, filepath.Base(f.FileName))
		if _, err := os.Lstat(dest); err == nil {
			return stepResult{kind: resSkipped, reason: f.FileName + " (already on the Mac)"}
		}
		if err := os.MkdirAll(folder, 0o755); err != nil {
			return stepResult{kind: resFailed, reason: err.Error()}
		}
		tmp, err := os.CreateTemp(folder, ".gogozune-*.part")
		if err != nil {
			return stepResult{kind: resFailed, reason: err.Error()}
		}
		part := tmp.Name()
		_ = tmp.Close()
		defer func() { _ = os.Remove(part) }()
		if err := reader.DownloadFile(ctx, f.ID, part, func(p model.TransferProgress) {
			s.reportProgressOwned(tok, p)
		}); err != nil {
			if device.IsStuck(err) {
				return stepResult{kind: resStuck, err: err}
			}
			return stepResult{kind: resFailed, reason: device.FriendlyMessage(err)}
		}
		info, err := os.Stat(part)
		if err != nil || (f.FileSize > 0 && uint64(info.Size()) != f.FileSize) {
			return stepResult{kind: resFailed, reason: "The copy was incomplete."}
		}
		if err := os.Link(part, dest); err != nil {
			return stepResult{kind: resFailed, reason: err.Error()}
		}
		return stepResult{kind: resSucceeded}
	})
	if run == nil {
		return
	}
	s.finish(ctx, run.summary, run.token, false, false)
}

// ReadPictureBytes downloads a picture's raw bytes into memory for thumbnail preview (read-only).
func (s *Store) ReadPictureBytes(ctx context.Context, id uint32) []byte {
	s.mu.Lock()
	reader := s.reader
	gen := s.generation
	phase := s.phase
	s.mu.Unlock()
	if reader == nil || phase != PhaseReady {
		return nil
	}
	tmp, err := os.CreateTemp("", "gogozune-thumb-*.jpg")
	if err != nil {
		return nil
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer func() { _ = os.Remove(tmpPath) }()

	if err := reader.DownloadFile(ctx, id, tmpPath, nil); err != nil {
		if device.IsStuck(err) {
			s.mu.Lock()
			if gen == s.generation {
				s.phase = PhaseStuck
			}
			s.mu.Unlock()
			s.notify()
		}
		return nil
	}
	s.mu.Lock()
	stale := gen != s.generation
	s.mu.Unlock()
	if stale {
		return nil
	}
	data, err := os.ReadFile(tmpPath)
	if err != nil {
		return nil
	}
	return data
}

// DeleteMediaFile removes a picture or video file from the Zune (requires Full Manage).
func (s *Store) DeleteMediaFile(ctx context.Context, mf model.MediaFile) bool {
	s.mu.Lock()
	if !s.allowFullManage || !s.safetyMode.CanDelete() || s.validateWritePreconditionsLocked(true) != nil {
		s.mu.Unlock()
		s.publishErrorSummary("Delete File", "Deleting photos or videos requires Full Manage mode and verified preconditions.")
		return false
	}
	writer := s.writer
	tok, ok := s.beginOpLocked("Delete File", 1)
	s.mu.Unlock()
	if !ok || writer == nil {
		return false
	}

	if err := writer.DeleteObject(ctx, mf.ID); err != nil {
		if device.IsStuck(err) {
			s.setStuckOwned(tok)
		}
		s.abortForUncertain(tok, mf.FileName, device.FriendlyMessage(err)+" Reconnect and rescan before retrying.")
		s.finish(ctx, OperationSummary{
			Title:     "Delete File",
			Uncertain: []Failure{{Name: mf.FileName, Reason: device.FriendlyMessage(err) + " Reconnect and rescan before retrying."}},
		}, tok, false, false)
		return false
	}
	exists, err := writer.ObjectExists(ctx, mf.ID)
	if err != nil {
		if device.IsStuck(err) {
			s.setStuckOwned(tok)
		}
		s.abortForUncertain(tok, mf.FileName, "Could not confirm deletion. Reconnect and rescan.")
		s.finish(ctx, OperationSummary{
			Title:     "Delete File",
			Uncertain: []Failure{{Name: mf.FileName, Reason: "Could not confirm deletion. Reconnect and rescan."}},
		}, tok, false, false)
		return false
	}
	if exists {
		s.finish(ctx, OperationSummary{
			Title:  "Delete File",
			Failed: []Failure{{Name: mf.FileName, Reason: "File is still on the Zune after deleting."}},
		}, tok, false, false)
		return false
	}

	s.mu.Lock()
	if s.ownsOpLocked(tok) && s.snapshot != nil {
		if mf.Kind == model.MediaKindPicture {
			for i, p := range s.snapshot.Pictures {
				if p.ID == mf.ID {
					s.snapshot.Pictures = append(s.snapshot.Pictures[:i], s.snapshot.Pictures[i+1:]...)
					break
				}
			}
		} else {
			for i, v := range s.snapshot.Videos {
				if v.ID == mf.ID {
					s.snapshot.Videos = append(s.snapshot.Videos[:i], s.snapshot.Videos[i+1:]...)
					break
				}
			}
		}
		s.snapshotDirty = true
		sum := OperationSummary{Title: "Delete File", Succeeded: []string{mf.FileName}}
		s.lastSummary = &sum
		s.activity = nil
		s.activeOpID = 0
		s.mu.Unlock()
		s.notify()
		return true
	}
	s.recordStaleLocked(tok, "Delete File", mf.FileName, unpluggedMessage)
	s.mu.Unlock()
	return false
}
