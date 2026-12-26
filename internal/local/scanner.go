package local

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gogozune/internal/library"
)

// ScanResult splits discovered files into MP3s and non-MP3s (hidden files skipped).
type ScanResult struct {
	MP3s    []string
	Skipped []string
}

// Scan recursively finds MP3 files under the given paths.
// Hidden files and directories (starting with '.') are ignored.
func Scan(paths []string) ScanResult {
	var mp3s, skipped []string
	consider := func(p string) {
		if strings.EqualFold(filepath.Ext(p), ".mp3") {
			mp3s = append(mp3s, p)
		} else {
			skipped = append(skipped, p)
		}
	}

	for _, root := range paths {
		info, err := os.Stat(root)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			consider(root)
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if path != root && strings.HasPrefix(d.Name(), ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type().IsRegular() {
				consider(path)
			}
			return nil
		})
	}

	byPath := func(s []string) {
		sort.Slice(s, func(i, j int) bool {
			return library.CompareNatural(s[i], s[j]) < 0
		})
	}
	byPath(mp3s)
	byPath(skipped)
	return ScanResult{MP3s: mp3s, Skipped: skipped}
}

// CoverImage returns cover.jpg, else folder.jpg, in the song's directory (case-insensitive).
func CoverImage(songPath string) string {
	dir := filepath.Dir(songPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, wanted := range []string{"cover.jpg", "folder.jpg"} {
		for _, entry := range entries {
			if !entry.IsDir() && strings.EqualFold(entry.Name(), wanted) {
				return filepath.Join(dir, entry.Name())
			}
		}
	}
	return ""
}
