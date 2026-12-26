package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	titleBarHeight = 52
	leftRailWidth  = 216
)

// Animations (automatically snap/crossfade when ReduceMotion is enabled).
var (
	snapAnim   = &ui.Transition{Animation: ui.Snappy}
	smoothAnim = &ui.Transition{Animation: ui.Smooth}
	slideTr    = &ui.Transition{Animation: ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut}, Size: true, Pose: true}
	dialogTr   = &ui.Transition{Animation: ui.Snappy}
	dialogEnt  = s.Of(s.Opacity(0), s.Scale(0.97), s.Y(5))
	dialogEx   = s.Of(s.Opacity(0), s.Scale(0.98), s.Y(3))
	drawerTr   = &ui.Transition{Animation: ui.Snappy, Height: true, Opacity: true}
	fadeEnter  = s.Of(s.Opacity(0), s.Y(6))
	fadeExit   = s.Of(s.Opacity(0), s.Y(4))
	hoverFade  = &ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}}
)

// Shared semantic styles driven exclusively through s.Palette (matching MyGo's
// official gallery & vibrancy demos so every built-in control stays cohesive).
var (
	clearBg  = s.Background(s.Transparent)
	opaqueBg = s.Background(s.Palette.Background)

	vLine = s.Of(s.Width(1), s.NoShrink(true), s.Background(s.Palette.Border))
	hLine = s.Of(s.Height(1), s.Width(s.Fill), s.NoShrink(true), s.Background(s.Palette.Border))

	titleBarBase = s.Of(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Height(titleBarHeight),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Gap(8),
	)

	iconBtnStyle = s.Of(
		s.Width(28),
		s.Height(28),
		s.Padding(0),
		s.Radius(6),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(s.Transparent),
		s.BorderWidth(0),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)

	rowActionBtnStyle = s.Of(
		s.Width(24),
		s.Height(24),
		s.Padding(0),
		s.Radius(5),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(s.Transparent),
		s.BorderWidth(0),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
	)

	rowActionsReveal = s.Of(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(2),
		s.Opacity(0),
		s.GroupHover(s.Opacity(1)),
		s.GroupFocusWithin(s.Opacity(1)),
		ui.Animate(hoverFade),
	)

	columnTitleStyle = s.Of(
		s.FontSize(11),
		s.FontWeight(s.Semibold),
		s.LetterSpacing(0.35),
		s.TextColor(s.Palette.TextMuted),
	)

	statusDot = s.Of(
		s.Width(7),
		s.Height(7),
		s.Radius(999),
		s.NoShrink(true),
	)

	formatPill = s.Of(
		s.Padding(1, 6),
		s.Radius(4),
		s.Background(s.Palette.Text.Alpha(0.065)),
		s.FontSize(10),
		s.FontWeight(s.Medium),
		s.TextColor(s.Palette.TextMuted),
		s.NoShrink(true),
	)

	// Card & surface tokens modeled on MyGo Gallery's cardLook.
	cardLook = s.Of(
		s.Padding(14),
		s.Gap(10),
		s.Radius(10),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.06)}),
	)

	statCardStyle = s.Of(
		s.Grow(1),
		s.Padding(10, 12),
		s.Radius(8),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Gap(2),
	)

	gridCardStyle = s.Of(
		s.Padding(8),
		s.Gap(7),
		s.Radius(10),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.05)}),
		s.Hover(s.BorderColor(s.Palette.Accent.Alpha(0.45)), s.Background(s.Palette.Surface.Alpha(0.55))),
		s.Pressed(s.Scale(0.985)),
		ui.Animate(snapAnim),
	)

	dialogPanelStyle = s.Of(
		s.Padding(22),
		s.Gap(14),
		s.Radius(12),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 16, Blur: 42, Color: s.RGBA(0, 0, 0, 0.28)}),
		ui.Animate(dialogTr),
		s.Enter(dialogEnt),
		s.Exit(dialogEx),
	)

	popoverPanelStyle = s.Of(
		s.Padding(8),
		s.Gap(2),
		s.Radius(10),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 10, Blur: 28, Color: s.RGBA(0, 0, 0, 0.18)}),
		ui.Animate(dialogTr),
		s.Enter(dialogEnt),
		s.Exit(dialogEx),
	)

	heroCardStyle = s.Of(
		s.Width(400),
		s.Padding(32, 34),
		s.Radius(16),
		s.Align(s.Center),
		s.Gap(12),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 8, Blur: 28, Color: s.RGBA(0, 0, 0, 0.10)}),
		ui.Animate(smoothAnim),
		s.Enter(fadeEnter),
		s.Exit(fadeExit),
	)

	footerStyle = s.Of(
		s.Width(s.Fill),
		s.Height(28),
		s.NoShrink(true),
		s.Padding(0, 14),
		s.Gap(10),
		s.Align(s.Center),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(s.Palette.Border),
	)

	// Harmonized translucent segmented control (uses ui.SegmentedBase).
	segTrackStyle = s.Of(
		s.Padding(2),
		s.Gap(2),
		s.Radius(7),
		s.Background(s.Palette.Text.Alpha(0.06)),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Align(s.Center),
	)
	segItemStyle = s.Of(
		s.Width(0),
		s.Grow(1),
		s.Height(22),
		s.Padding(0, 6),
		s.Radius(5),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		s.TextColor(s.Palette.TextMuted),
		s.FontSize(11.5),
		s.FontWeight(s.Medium),
		s.Hover(s.TextColor(s.Palette.Text)),
		s.Checked(
			s.Background(s.LightDark(s.Hex("#FFFFFF"), s.RGBA(255, 255, 255, 0.16))),
			s.TextColor(s.Palette.Text),
			s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(0, 0, 0, 0.12)}),
		),
		ui.Animate(snapAnim),
	)
)

// buildThemes extends MyGo's native LightTheme and DarkTheme zinc palettes
// with a calm, high-contrast sky accent so every built-in widget harmonizes.
func buildThemes() (light, dark *ui.Theme) {
	lt := *ui.LightTheme()
	lt.Background = s.Hex("#FFFFFF")
	lt.Surface = s.Hex("#F4F4F5")
	lt.SurfaceHover = s.Hex("#EAEAEF")
	lt.SurfacePressed = s.Hex("#E0E0E6")
	lt.Border = s.RGBA(24, 24, 27, 0.09)
	lt.BorderStrong = s.RGBA(24, 24, 27, 0.18)
	lt.Text = s.Hex("#18181B")
	lt.TextMuted = s.Hex("#71717A")
	lt.Accent = s.Hex("#0284C7")
	lt.AccentHover = s.Hex("#0369A1")
	lt.AccentPressed = s.Hex("#075985")
	lt.AccentText = s.Hex("#FFFFFF")
	lt.Selection = s.RGBA(2, 132, 199, 0.14)
	lt.Focus = s.RGBA(2, 132, 199, 0.50)
	lt.Success = s.Hex("#16A34A")
	lt.Warning = s.Hex("#D97706")
	lt.Danger = s.Hex("#DC2626")
	lt.Radius = 7

	dk := *ui.DarkTheme()
	dk.Background = s.Hex("#18181B")
	dk.Surface = s.Hex("#222226")
	dk.SurfaceHover = s.Hex("#2C2C31")
	dk.SurfacePressed = s.Hex("#35353B")
	dk.Border = s.RGBA(255, 255, 255, 0.09)
	dk.BorderStrong = s.RGBA(255, 255, 255, 0.17)
	dk.Text = s.Hex("#F4F4F5")
	dk.TextMuted = s.Hex("#A1A1AA")
	dk.Accent = s.Hex("#0EA5E9")
	dk.AccentHover = s.Hex("#38BDF8")
	dk.AccentPressed = s.Hex("#0284C7")
	dk.AccentText = s.Hex("#FFFFFF")
	dk.Selection = s.RGBA(14, 165, 233, 0.24)
	dk.Focus = s.RGBA(56, 189, 248, 0.55)
	dk.Success = s.Hex("#22C55E")
	dk.Warning = s.Hex("#F59E0B")
	dk.Danger = s.Hex("#EF4444")
	dk.Radius = 7

	return &lt, &dk
}
