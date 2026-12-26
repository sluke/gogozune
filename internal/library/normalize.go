package library

import (
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Pooled per-goroutine text processors: *collate.Collator, cases.Caser, and
// transform.Transformer hold mutable scratch buffers and are NOT goroutine-safe
// as shared globals.
var (
	collatorPool = sync.Pool{
		New: func() any {
			return collate.New(language.English, collate.IgnoreCase, collate.Numeric)
		},
	}
	foldCaserPool = sync.Pool{
		New: func() any {
			c := cases.Fold()
			return &c
		},
	}
	diacriticStripPool = sync.Pool{
		New: func() any {
			return transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
		},
	}
)

// CompareNatural compares two strings in localized natural order (thread-safe).
func CompareNatural(a, b string) int {
	col := collatorPool.Get().(*collate.Collator)
	defer collatorPool.Put(col)
	return col.CompareString(a, b)
}

// NormalizeNFC trims whitespace and converts macOS NFD strings to NFC.
func NormalizeNFC(s string) string {
	trimmed := strings.TrimSpace(s)
	if isASCII(trimmed) {
		return trimmed
	}
	return norm.NFC.String(trimmed)
}

// NormalizeKey produces a canonical comparison key (NFC + Trim + CaseFold).
// Used consistently by LibraryIndex grouping and duplicate detection.
func NormalizeKey(s string) string {
	trimmed := strings.TrimSpace(s)
	if isASCII(trimmed) {
		return asciiLower(trimmed)
	}
	c := foldCaserPool.Get().(*cases.Caser)
	defer foldCaserPool.Put(c)
	return c.String(norm.NFC.String(trimmed))
}

// FoldGroup produces a case- and diacritic-insensitive grouping key (thread-safe).
func FoldGroup(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	if isASCII(trimmed) {
		return asciiLower(trimmed)
	}
	t := diacriticStripPool.Get().(transform.Transformer)
	t.Reset()
	stripped, _, err := transform.String(t, trimmed)
	diacriticStripPool.Put(t)
	if err != nil {
		stripped = norm.NFC.String(trimmed)
	}
	c := foldCaserPool.Get().(*cases.Caser)
	defer foldCaserPool.Put(c)
	return c.String(stripped)
}

// ContainsFold reports whether haystack contains needle, ignoring case and diacritics.
func ContainsFold(haystack, needle string) bool {
	if needle == "" {
		return true
	}
	return strings.Contains(FoldGroup(haystack), FoldGroup(needle))
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func asciiLower(s string) string {
	hasUpper := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			hasUpper = true
			break
		}
	}
	if !hasUpper {
		return s
	}
	b := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b[i] = c
	}
	return string(b)
}
