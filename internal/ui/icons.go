package ui

import (
	_ "embed"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/app_icon.png
var embeddedAppIconPNG []byte

var (
	appIconOnce   sync.Once
	appIconBitmap *ui.Bitmap
)

func loadAppIcon() *ui.Bitmap {
	appIconOnce.Do(func() {
		bm, err := ui.DecodeBitmap(embeddedAppIconPNG)
		if err == nil {
			appIconBitmap = bm
		}
	})
	return appIconBitmap
}

func svgIcon(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round">` +
			shapes + `</svg>`,
	))
}

var (
	iconSidebar  = svgIcon(`<rect x="1.5" y="2.5" width="13" height="11" rx="2"/><path d="M5.75 2.5v11"/>`)
	iconPlus     = svgIcon(`<path d="M8 3.25v9.5M3.25 8h9.5"/>`)
	iconDownload = svgIcon(`<path d="M8 2.5v7.5m0 0-3-3m3 3 3-3M2.5 12.25v.5A1.25 1.25 0 0 0 3.75 14h8.5a1.25 1.25 0 0 0 1.25-1.25v-.5"/>`)
	iconShield   = svgIcon(`<path d="M8 1.75 2.75 3.8v4.1c0 3.35 2.25 5.45 5.25 6.35 3-.9 5.25-3 5.25-6.35V3.8L8 1.75z"/>`)
	iconLock     = svgIcon(`<rect x="3.25" y="7" width="9.5" height="6.75" rx="1.75"/><path d="M5.5 7V5.25a2.5 2.5 0 0 1 5 0V7"/>`)
	iconUnlock   = svgIcon(`<rect x="3.25" y="7" width="9.5" height="6.75" rx="1.75"/><path d="M5.5 7V5.25a2.5 2.5 0 0 1 4.7-1.15"/>`)
	iconMusic    = svgIcon(`<path d="M6.25 11.75V4.25l7-1.5v7.5"/><circle cx="4.5" cy="11.75" r="1.75"/><circle cx="11.5" cy="10.25" r="1.75"/>`)
	iconAlert    = svgIcon(`<path d="M7.15 2.65 1.8 12.1a1 1 0 0 0 .86 1.5h10.68a1 1 0 0 0 .86-1.5L8.85 2.65a1 1 0 0 0-1.7 0z"/><path d="M8 6.25v3.25M8 11.5h.01"/>`)
	iconCheck    = svgIcon(`<path d="M3.25 8.25 6.5 11.5l6.25-6.75"/>`)
	iconX        = svgIcon(`<path d="M4.25 4.25l7.5 7.5M11.75 4.25l-7.5 7.5"/>`)
	iconRefresh  = svgIcon(`<path d="M13 8a5 5 0 1 1-1.3-3.35M13 2.75v2.4h-2.4"/>`)
	iconChevron  = svgIcon(`<path d="M6.25 4l4 4-4 4"/>`)
	iconList     = svgIcon(`<path d="M5.5 4h8M5.5 8h8M5.5 12h8M2.75 4h.01M2.75 8h.01M2.75 12h.01"/>`)
	iconHardDisk = svgIcon(`<rect x="2" y="3.5" width="12" height="9" rx="1.75"/><path d="M2 8.75h12M10.75 10.65h.01"/>`)
	iconImage    = svgIcon(`<rect x="2" y="2.5" width="12" height="11" rx="1.75"/><circle cx="5.75" cy="6" r="1.15"/><path d="M2.5 11.75 6.25 8l3 2.75 2-1.75 2.25 2.25"/>`)
	iconVideo    = svgIcon(`<rect x="1.75" y="3.5" width="9" height="9" rx="1.75"/><path d="M10.75 6.75 14.25 4.75v6.5l-3.5-2"/>`)
	iconTag      = svgIcon(`<path d="M2.5 8.25V3.5a1 1 0 0 1 1-1h4.75l5.25 5.25a1.25 1.25 0 0 1 0 1.77l-3.98 3.98a1.25 1.25 0 0 1-1.77 0L2.5 8.25z"/><circle cx="5.5" cy="5.5" r="0.9"/>`)
	iconTrash    = svgIcon(`<path d="M2.75 4.5h10.5M6 4.5V3a1 1 0 0 1 1-1h2a1 1 0 0 1 1 1v1.5M12.25 4.5l-.6 8.2a1.25 1.25 0 0 1-1.25 1.15H5.6a1.25 1.25 0 0 1-1.25-1.15l-.6-8.2"/>`)
)

// zuneEmblem renders the unified Gogozune AppIcon (extracted byte-for-byte
// from AppIcon.icns) so Dock, title bar, and status views share one mark.
func zuneEmblem(size float32) ui.Element {
	if bm := loadAppIcon(); bm != nil {
		return ui.Image(bm).Fit(ui.Contain).Label("Gogozune icon").
			Style(s.Of(s.Width(size), s.Height(size), s.NoShrink(true)))
	}
	return ui.Box().Style(s.Of(s.Width(size), s.Height(size), s.NoShrink(true)))
}
