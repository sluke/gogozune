package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"gogozune/internal/model"
)

// ErrManifestExists indicates manifest.json already exists in the destination directory.
var ErrManifestExists = errors.New("manifest.json already exists")

// ExportRelativePath builds `<Artist>/<Album>/<NN> <Title>.<ext>` with sanitized path segments.
func ExportRelativePath(item model.MediaItem) string {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(item.FileName)), ".")
	if ext == "" {
		ext = string(item.Format)
	}
	var name string
	if item.TrackNumber > 0 {
		name = fmt.Sprintf("%02d %s", item.TrackNumber, sanitizeComponent(item.Title))
	} else {
		name = sanitizeComponent(item.Title)
	}
	return filepath.Join(sanitizeComponent(item.Artist), sanitizeComponent(item.Album), name+"."+ext)
}

func sanitizeComponent(s string) string {
	cleaned := norm.NFC.String(s)
	cleaned = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return '_'
		}
		if r == '/' || r == '\\' || r == ':' {
			return '_'
		}
		return r
	}, cleaned)
	cleaned = strings.TrimSpace(cleaned)
	cleaned = strings.TrimLeft(cleaned, ".")
	cleaned = strings.TrimRight(cleaned, ". ")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return "Unknown"
	}
	return cleaned
}

// ExportConflict describes two or more items that sanitize to the same destination path.
type ExportConflict struct {
	RelativePath string
	ItemIDs      []uint32
}

// DetectExportConflicts finds case, Unicode-normalization, and sanitization collisions before exporting.
func DetectExportConflicts(items []model.MediaItem) []ExportConflict {
	byPath := make(map[string][]uint32)
	var order []string
	for _, item := range items {
		rel := ExportRelativePath(item)
		key := strings.ToLower(norm.NFC.String(rel))
		if _, exists := byPath[key]; !exists {
			order = append(order, rel)
		}
		byPath[key] = append(byPath[key], item.ID)
	}
	var conflicts []ExportConflict
	for _, rel := range order {
		ids := byPath[strings.ToLower(norm.NFC.String(rel))]
		if len(ids) > 1 {
			conflicts = append(conflicts, ExportConflict{RelativePath: rel, ItemIDs: ids})
		}
	}
	return conflicts
}

// BackupEntry records one exported file inside manifest.json.
type BackupEntry struct {
	ID           uint32 `json:"id"`
	Title        string `json:"title"`
	Artist       string `json:"artist"`
	Album        string `json:"album"`
	TrackNumber  int    `json:"track_number"`
	Format       string `json:"format"`
	RelativePath string `json:"relative_path"`
	FileSize     uint64 `json:"file_size"`
	SHA256       string `json:"sha256"`
}

// BackupManifest records metadata and checksums for an exported backup directory.
type BackupManifest struct {
	CreatedAt  string        `json:"created_at"`
	DeviceName string        `json:"device_name"`
	Scope      string        `json:"scope,omitempty"`
	Entries    []BackupEntry `json:"entries"`
}

// FileSHA256 computes the hex-encoded SHA-256 checksum of path.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// VerifyBackupEntries checks that entries match expectedIDs 1-to-1 with no missing,
// duplicate, or unexpected track IDs.
func VerifyBackupEntries(expectedIDs []uint32, entries []BackupEntry) error {
	expected := make(map[uint32]struct{}, len(expectedIDs))
	for _, id := range expectedIDs {
		expected[id] = struct{}{}
	}
	seen := make(map[uint32]struct{}, len(entries))
	for _, e := range entries {
		if _, dup := seen[e.ID]; dup {
			return fmt.Errorf("duplicate backup entry for track id %d", e.ID)
		}
		seen[e.ID] = struct{}{}
		if _, want := expected[e.ID]; !want {
			return fmt.Errorf("unexpected backup entry for track id %d", e.ID)
		}
		if e.SHA256 == "" {
			return fmt.Errorf("missing sha256 checksum for track id %d", e.ID)
		}
	}
	for id := range expected {
		if _, ok := seen[id]; !ok {
			return fmt.Errorf("missing backup entry for track id %d", id)
		}
	}
	return nil
}

// VerifyBackupFiles re-reads every file listed in manifest from destDir and
// confirms its byte size and SHA-256 digest match the manifest record.
func VerifyBackupFiles(destDir string, manifest BackupManifest) error {
	for _, e := range manifest.Entries {
		p := filepath.Join(destDir, e.RelativePath)
		info, err := os.Stat(p)
		if err != nil {
			return fmt.Errorf("verify %s: %w", e.RelativePath, err)
		}
		if uint64(info.Size()) != e.FileSize {
			return fmt.Errorf("verify %s: size %d != expected %d", e.RelativePath, info.Size(), e.FileSize)
		}
		sum, err := FileSHA256(p)
		if err != nil {
			return fmt.Errorf("verify %s checksum: %w", e.RelativePath, err)
		}
		if sum != e.SHA256 {
			return fmt.Errorf("verify %s: sha256 mismatch (got %s, want %s)", e.RelativePath, sum, e.SHA256)
		}
	}
	return nil
}

// WriteBackupManifest writes manifest.json into destDir atomically without
// overwriting any existing manifest.json file.
func WriteBackupManifest(destDir, deviceName string, entries []BackupEntry) error {
	m := BackupManifest{
		CreatedAt:  time.Now().UTC().Format(time.RFC3339),
		DeviceName: deviceName,
		Scope:      "audio_tracks",
		Entries:    entries,
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	finalPath := filepath.Join(destDir, "manifest.json")
	if _, err := os.Lstat(finalPath); err == nil {
		return ErrManifestExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	tmp, err := os.CreateTemp(destDir, ".gogozune-manifest-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	// Atomic publish without overwriting an existing manifest.json.
	if err := os.Link(tmpPath, finalPath); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrManifestExists
		}
		return err
	}
	cleanup = false
	_ = os.Remove(tmpPath)
	return nil
}

// FormatBytes formats a byte count using decimal SI units (matching macOS Finder / ByteCountFormatter).
func FormatBytes(bytes uint64) string {
	const (
		kb = 1000.0
		mb = 1000.0 * kb
		gb = 1000.0 * mb
	)
	b := float64(bytes)
	switch {
	case b >= gb:
		return fmt.Sprintf("%.2f GB", b/gb)
	case b >= mb:
		return fmt.Sprintf("%.1f MB", b/mb)
	case b >= kb:
		return fmt.Sprintf("%.0f KB", b/kb)
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}
