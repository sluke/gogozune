package ui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gogozune/internal/device"
	"gogozune/internal/store"
)

func heroShell(body func()) {
	ui.Column().Style(s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Padding(32),
	)).Children(func() {
		ui.Column().Style(heroCardStyle).Children(body)
	})
}

func buildWaitingView() {
	heroShell(func() {
		zuneEmblem(84)
		ui.Text("Connect your Zune").Style(s.Of(s.FontSize(21), s.FontWeight(s.Semibold)))
		ui.Text("Plug in a Zune 30 (045E:0710) over USB. Connects in Read-Only mode.").
			Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center), s.LineHeight(1.45)))
		ui.Row().Style(s.Of(
			s.Margin(4, 0, 0, 0),
			s.Padding(4, 10),
			s.Radius(999),
			s.Gap(6),
			s.Align(s.Center),
			s.Background(s.Palette.Accent.Alpha(0.10)),
		)).Children(func() {
			ui.Box().Style(s.Of(statusDot, s.Background(s.Palette.Accent)))
			ui.Text("Read-Only by default").Style(s.Of(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Accent)))
		})
	})
}

func buildConnectingView(c *Controller) {
	heroShell(func() {
		zuneEmblem(76)
		ui.Text(func() string {
			cs := c.view.Get().ConnectStatus
			if cs != nil && cs.Label != "" {
				return cs.Label
			}
			return "Reading your Zune…"
		}).Style(s.Of(s.FontSize(16), s.FontWeight(s.Semibold)))

		ui.ProgressBar(func() float64 {
			cs := c.view.Get().ConnectStatus
			if cs == nil {
				return -1
			}
			return cs.Fraction
		}).Label("Connect progress").Style(s.Of(s.Width(280), s.Height(6), s.Radius(999)))

		ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(8))).Children(func() {
			ui.Spinner().Style(s.Of(s.Width(13), s.Height(13)))
			ui.Text(func() string {
				cs := c.view.Get().ConnectStatus
				if cs == nil {
					return "Verifying MTPZ…"
				}
				return fmt.Sprintf("%.0f%% complete", cs.Fraction*100)
			}).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
		})
	})
}

func buildStuckView() {
	heroShell(func() {
		ui.Box().Style(s.Of(
			s.Width(56), s.Height(56), s.Radius(14),
			s.Background(s.Palette.Warning.Alpha(0.14)),
			s.Align(s.Center), s.Justify(s.Center),
		)).Children(func() {
			ui.Icon(iconAlert).Style(s.Of(s.Width(26), s.Height(26), s.TextColor(s.Palette.Warning)))
		})
		ui.Text("Zune Not Responding").Style(s.Of(s.FontSize(19), s.FontWeight(s.Semibold)))
		ui.Text(device.StuckMessage).
			Style(s.Of(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center), s.LineHeight(1.5)))
	})
}

func buildFailedView(c *Controller) {
	heroShell(func() {
		ui.Box().Style(s.Of(
			s.Width(56), s.Height(56), s.Radius(14),
			s.Background(s.Palette.Danger.Alpha(0.12)),
			s.Align(s.Center), s.Justify(s.Center),
		)).Children(func() {
			ui.Icon(iconAlert).Style(s.Of(s.Width(26), s.Height(26), s.TextColor(s.Palette.Danger)))
		})
		ui.Text("Could Not Connect").Style(s.Of(s.FontSize(19), s.FontWeight(s.Semibold)))
		ui.Text(func() string {
			msg := c.view.Get().FailureMessage
			if msg == "" {
				return "Failed to open the device."
			}
			return msg
		}).Style(s.Of(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center), s.LineHeight(1.5)))

		ui.PrimaryButton("").Label("Retry").
			Disabled(func() bool { return c.view.Get().Phase == store.PhaseConnecting }).
			Style(s.Of(s.Margin(6, 0, 0, 0), s.Padding(0, 16), s.Gap(6))).
			OnClick(func() {
				go c.Store.Reconnect(c.ctx)
			}).
			Children(func() {
				ui.Icon(iconRefresh).Style(s.Of(s.Width(13), s.Height(13)))
				ui.Text("Retry").Style(s.Of(s.FontSize(13), s.FontWeight(s.Medium)))
			})
	})
}
