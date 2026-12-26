package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gogozune/internal/model"
	"gogozune/internal/planning"
	"gogozune/internal/store"
)

func buildFlowDialogs(c *Controller) {
	dupOpen := ui.NewSignal(false)
	previewOpen := ui.NewSignal(false)
	deleteFirstOpen := ui.NewSignal(false)
	errorOpen := ui.NewSignal(false)

	ui.Effect(func() {
		k := c.flow.Get().Kind
		dupOpen.Set(k == store.FlowDuplicates)
		previewOpen.Set(k == store.FlowPlanPreview)
		deleteFirstOpen.Set(k == store.FlowConfirmDeleteFirst)
		errorOpen.Set(k == store.FlowError)
	})

	// Duplicate resolution dialog (Full Manage only)
	ui.Dialog(dupOpen, func(panel ui.Element) {
		panel.Label("Duplicate Songs").Style(s.Of(s.Width(540), dialogPanelStyle))
		fs := c.flow.Peek()
		ui.Column().Style(s.Gap(3)).Children(func() {
			ui.Text("Duplicate Songs Found").Style(s.Of(s.FontSize(17), s.FontWeight(s.Semibold)))
			ui.Text("Choose whether to skip or overwrite each song already on the Zune.").
				Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
		})

		ui.ScrollView().Style(s.Of(s.MaxHeight(260), s.Width(s.Fill))).Children(func() {
			ui.Column().Style(s.Gap(6)).Children(func() {
				for _, dup := range fs.Preparation.Duplicates {
					d := dup
					path := d.Incoming.Path
					ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Align(s.Center), s.Gap(10),
						s.Padding(8, 10), s.Radius(8),
						s.Background(s.Palette.Surface),
						s.BorderWidth(1), s.BorderColor(s.Palette.Border),
					)).Children(func() {
						ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(1))).Children(func() {
							ui.Text(d.Incoming.Title).Style(s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.SingleLine(true)))
							ui.Text(fmt.Sprintf("%s — %s (%d match on Zune)", d.Incoming.Artist, d.Incoming.Album, len(d.Existing))).
								Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)))
						})
						ui.Button(func() string {
							if c.dupChoices.Get()[path] == planning.ChoiceOverwrite {
								return "Overwrite"
							}
							return "Skip"
						}).OnClick(func() {
							next := cloneChoices(c.dupChoices.Peek())
							if next[path] == planning.ChoiceOverwrite {
								next[path] = planning.ChoiceSkip
							} else {
								next[path] = planning.ChoiceOverwrite
							}
							c.dupChoices.Set(next)
						})
					})
				}
			})
		})

		ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
			ui.Button("Skip All").OnClick(func() {
				next := map[string]planning.DuplicateChoice{}
				for _, d := range fs.Preparation.Duplicates {
					next[d.Incoming.Path] = planning.ChoiceSkip
				}
				c.dupChoices.Set(next)
			})
			ui.Button("Overwrite All").OnClick(func() {
				next := map[string]planning.DuplicateChoice{}
				for _, d := range fs.Preparation.Duplicates {
					next[d.Incoming.Path] = planning.ChoiceOverwrite
				}
				c.dupChoices.Set(next)
			})
			ui.Spacer()
			ui.Button("Cancel").OnClick(func() { c.Flow.Cancel() })
			ui.PrimaryButton("Preview Plan").OnClick(func() {
				c.Flow.ResolveDuplicates(fs.Preparation, c.dupChoices.Peek())
			})
		})
	})

	// Mandatory Sync Plan Preview dialog
	ui.Dialog(previewOpen, func(panel ui.Element) {
		panel.Label("Sync Plan Preview").Style(s.Of(s.Width(500), dialogPanelStyle))
		fs := c.flow.Peek()
		st := c.view.Peek()
		p := fs.Preview

		ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(10))).Children(func() {
			ui.Box().Style(s.Of(
				s.Width(32), s.Height(32), s.Radius(8),
				s.Background(s.Palette.Accent.Alpha(0.12)),
				s.Align(s.Center), s.Justify(s.Center),
			)).Children(func() {
				ui.Icon(iconShield).Style(s.Of(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent)))
			})
			ui.Column().Style(s.Gap(1)).Children(func() {
				ui.Text("Sync Plan Preview").Style(s.Of(s.FontSize(17), s.FontWeight(s.Semibold)))
				ui.Text(fmt.Sprintf("Mode: %s · Review before copying", st.SafetyMode)).
					Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
			})
		})

		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
			metricTile("NEW", fmt.Sprintf("%d", p.NewSongs), s.Palette.Accent)
			metricTile("REPLACE", fmt.Sprintf("%d", p.ReplaceSongs), s.Palette.Warning)
			metricTile("SKIPPED", fmt.Sprintf("%d", p.SkippedDuplicates+p.SkippedInBatch+p.SkippedNonMP3+p.SkippedUnreadable), s.Palette.TextMuted)
			metricTile("INCOMING", planning.FormatBytes(p.IncomingBytes), s.Palette.Success)
		})

		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.Padding(11, 13),
			s.Radius(8),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
			s.Gap(4),
		)).Children(func() {
			if len(p.NewAlbums) > 0 {
				ui.Text("New albums: " + strings.Join(p.NewAlbums, ", ")).Style(s.FontSize(12))
			}
			if len(p.AppendAlbums) > 0 {
				ui.Text("Append to albums: " + strings.Join(p.AppendAlbums, ", ")).Style(s.FontSize(12))
			}
			if len(p.AlbumArtAlbums) > 0 {
				ui.Text("Set cover art on new albums: " + strings.Join(p.AlbumArtAlbums, ", ")).Style(s.FontSize(12))
			}
			ui.Text(fmt.Sprintf("Peak needed: %s · Free before: %s",
				planning.FormatBytes(p.PeakRequiredBytes),
				planning.FormatBytes(p.FreeBytesBefore))).
				Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
			if p.SkippedDuplicates > 0 || p.SkippedNonMP3 > 0 || p.SkippedUnreadable > 0 || p.SkippedInBatch > 0 {
				ui.Text(fmt.Sprintf("Breakdown: %d dup, %d twice, %d non-MP3, %d unreadable",
					p.SkippedDuplicates, p.SkippedInBatch, p.SkippedNonMP3, p.SkippedUnreadable)).
					Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
			}
		})

		if st.SafetyMode.CanAddTrack() && len(fs.Plan.Steps) > 0 {
			ui.Checkbox(c.backupChecked, "I confirmed device model, firmware 3.3, power, and backup")
		} else if st.SafetyMode == model.SafetyReadOnly {
			ui.Text("Read-Only preview only. Switch to Add-Only in the toolbar to copy.").
				Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
		}

		ui.Row().Style(s.Of(s.Gap(8), s.Justify(s.End))).Children(func() {
			ui.Button("Close").OnClick(func() { c.Flow.Cancel() })
			if st.SafetyMode.CanAddTrack() && len(fs.Plan.Steps) > 0 {
				ui.PrimaryButton("Start Copy").
					Disabled(func() bool { return !c.backupChecked.Get() }).
					OnClick(func() {
						go c.Flow.ConfirmPlanWithAck(c.ctx, store.WriteConfirmation{
							TargetConfirmed:     true,
							Firmware33Confirmed: true,
							BackupConfirmed:     true,
							PowerConfirmed:      true,
						})
					})
			}
		})
	})

	ui.AlertDialog(deleteFirstOpen, "Delete existing copies first?",
		func() string { return c.flow.Get().Message },
		ui.AlertButton{Label: "Cancel", OnClick: func() { c.Flow.Cancel() }},
		ui.AlertButton{Label: "Delete First & Copy", Destructive: true, OnClick: func() {
			go c.Flow.ConfirmDeleteFirst(c.ctx)
		}},
	)

	ui.AlertDialog(errorOpen, "Cannot Continue",
		func() string { return c.flow.Get().Message },
		ui.AlertButton{Label: "OK", OnClick: func() { c.Flow.Cancel() }},
	)
}

func metricTile(label, value string, accent s.Color) {
	ui.Column().Style(statCardStyle).Children(func() {
		ui.Text(label).Style(s.Of(s.FontSize(10), s.FontWeight(s.Semibold), s.LetterSpacing(0.4), s.TextColor(s.Palette.TextMuted)))
		ui.Text(value).Style(s.Of(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(accent)))
	})
}

func buildAlertDialogs(c *Controller) {
	ui.AlertDialog(c.deleteAlert, "Delete from Zune?",
		func() string {
			p := c.pendingDelete.Get()
			if p == nil {
				return ""
			}
			return p.ConfirmationText
		},
		ui.AlertButton{Label: "Cancel", OnClick: func() {
			c.pendingDelete.Set(nil)
		}},
		ui.AlertButton{Label: "Delete", Destructive: true, OnClick: func() {
			c.confirmDelete()
		}},
	)

	modeErrOpen := ui.NewSignal(false)
	ui.Effect(func() {
		modeErrOpen.Set(c.modeError.Get() != "")
	})
	ui.AlertDialog(modeErrOpen, "Cannot Change Safety Mode",
		func() string { return c.modeError.Get() },
		ui.AlertButton{Label: "OK", OnClick: func() { c.modeError.Set("") }},
	)
}

func cloneChoices(m map[string]planning.DuplicateChoice) map[string]planning.DuplicateChoice {
	out := make(map[string]planning.DuplicateChoice, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
