package ui

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gogozune/internal/model"
	"gogozune/internal/planning"
)

func buildPhotosView(c *Controller) {
	pics := ui.NewMemoFunc(func() []model.MediaFile {
		st := c.view.Get()
		if st.Snapshot == nil {
			return nil
		}
		q := strings.ToLower(strings.TrimSpace(st.SearchText))
		if q == "" {
			return st.Snapshot.Pictures
		}
		var out []model.MediaFile
		for _, p := range st.Snapshot.Pictures {
			if strings.Contains(strings.ToLower(p.FileName), q) {
				out = append(out, p)
			}
		}
		return out
	}, nil)

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).Children(func() {
		ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Height(34), s.NoShrink(true),
			s.Padding(0, 16), s.Gap(8), s.Align(s.Center),
			s.Background(s.Palette.Surface),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
		)).Children(func() {
			ui.Text("PHOTOS").Style(columnTitleStyle)
			ui.Badge(func() string { return fmt.Sprintf("%d", len(pics.Get())) })
			ui.Spacer()
			ui.Text("Auto-oriented JPEG, max 640px").
				Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted)))
		})

		ui.Show(func() bool { return len(pics.Get()) == 0 }, func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8))).Children(func() {
				ui.Icon(iconImage).Style(s.Of(s.Width(28), s.Height(28), s.TextColor(s.Palette.TextMuted)))
				ui.Text("No photos on Zune").Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted)))
			})
		}, func() {
			ui.GridView(pics, func(p model.MediaFile) uint32 { return p.ID }, func(p model.MediaFile, _ ui.ListRow) {
				pic := p
				card := ui.Column().Style(s.Of(gridCardStyle, s.Width(s.Fill), s.Height(s.Fill)))
				card.ContextMenu(func(m *ui.Menu) {
					m.Item("Save to Mac…").OnClick(func() {
						c.triggerMediaExport(pic)
					})
					if st := c.view.Peek(); st.FullManageEnable && st.SafetyMode.CanDelete() {
						m.Separator()
						m.Item("Delete Photo…").OnClick(func() {
							c.requestDeleteMedia(pic)
						})
					}
				})
				card.Children(func() {
					buildPictureThumbFill(c, pic.ID)
					ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(2), s.NoShrink(true))).Children(func() {
						ui.Text(pic.FileName).Style(s.Of(s.FontSize(12.5), s.FontWeight(s.Medium), s.SingleLine(true)))
						ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(4))).Children(func() {
							ui.Text(strings.ToUpper(string(pic.Format))).Style(formatPill)
							ui.Spacer()
							ui.Text(planning.FormatBytes(pic.FileSize)).Style(s.Of(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted)))
						})
					})
				})
			}).CellSize(176, 174).
				ItemLabel(func(p model.MediaFile) string { return p.FileName }).
				Label("Photos").
				Style(s.Of(s.Grow(1), s.Padding(16), s.Gap(14)))
		})
	})
}

func buildPictureThumbFill(c *Controller, id uint32) {
	ui.Box().Style(s.Of(
		s.Width(s.Fill), s.Grow(1), s.MinHeight(104), s.Radius(7),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Align(s.Center), s.Justify(s.Center),
		s.Overflow(s.Clip),
	)).Children(func() {
		ui.Show(func() bool {
			_ = c.picBump.Get()
			return c.loadPictureThumb(id) != nil
		}, func() {
			bm := c.loadPictureThumb(id)
			if bm != nil {
				ui.Image(bm).Fit(ui.Cover).Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).
					ContentTransition(ui.ContentTransition{Animation: ui.Smooth})
			}
		}, func() {
			ui.Icon(iconImage).Style(s.Of(s.Width(24), s.Height(24), s.TextColor(s.Palette.TextMuted)))
		})
	})
}

func sortMediaFiles(files []model.MediaFile, order ui.SortOrder) []model.MediaFile {
	out := slices.Clone(files)
	slices.SortStableFunc(out, func(a, b model.MediaFile) int {
		var d int
		switch order.Column {
		case "Format":
			d = strings.Compare(string(a.Format), string(b.Format))
		case "Size":
			switch {
			case a.FileSize < b.FileSize:
				d = -1
			case a.FileSize > b.FileSize:
				d = 1
			}
		default:
			d = strings.Compare(strings.ToLower(a.FileName), strings.ToLower(b.FileName))
		}
		if order.Descending {
			return -d
		}
		return d
	})
	return out
}

func buildVideosView(c *Controller) {
	vids := ui.NewMemoFunc(func() []model.MediaFile {
		st := c.view.Get()
		if st.Snapshot == nil {
			return nil
		}
		q := strings.ToLower(strings.TrimSpace(st.SearchText))
		var out []model.MediaFile
		for _, v := range st.Snapshot.Videos {
			if q == "" || strings.Contains(strings.ToLower(v.FileName), q) {
				out = append(out, v)
			}
		}
		return sortMediaFiles(out, c.videoSort.Get())
	}, nil)

	cols := []ui.TableColumn{
		{Title: "Name", Sortable: true},
		{Title: "Format", Width: 76, Align: s.Center, Sortable: true},
		{Title: "Size", Width: 90, Align: s.End, Sortable: true},
		{Title: "", Width: 68, Align: s.End},
	}

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).Children(func() {
		ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Height(34), s.NoShrink(true),
			s.Padding(0, 16), s.Gap(8), s.Align(s.Center),
			s.Background(s.Palette.Surface),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
		)).Children(func() {
			ui.Text("VIDEOS").Style(columnTitleStyle)
			ui.Badge(func() string { return fmt.Sprintf("%d", len(vids.Get())) })
			ui.Spacer()
			ui.Text("Direct sync · no transcoding · 320×240 WMV recommended").
				Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted)))
		})

		ui.Show(func() bool { return len(vids.Get()) == 0 }, func() {
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8))).Children(func() {
				ui.Icon(iconVideo).Style(s.Of(s.Width(28), s.Height(28), s.TextColor(s.Palette.TextMuted)))
				ui.Text("No videos on Zune").Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted)))
				ui.Text("Supports .wmv, .mp4, .m4v — synced directly without transcoding.").
					Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
			})
		}, func() {
			ui.Table(vids, func(v model.MediaFile) uint32 { return v.ID }, cols, func(vid model.MediaFile, col int) {
				switch col {
				case 0:
					ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(8), s.MinWidth(0))).Children(func() {
						ui.Icon(iconVideo).Style(s.Of(s.Width(14), s.Height(14), s.TextColor(s.Palette.Accent), s.NoShrink(true)))
						ui.Text(vid.FileName).Style(s.Of(s.FontSize(12.5), s.SingleLine(true)))
					})
				case 1:
					ui.Text(strings.ToUpper(string(vid.Format))).Style(formatPill)
				case 2:
					ui.Text(planning.FormatBytes(vid.FileSize)).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
				case 3:
					ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(2))).Children(func() {
						ui.Button("").Style(rowActionBtnStyle).Label("Save video to Mac").Tooltip("Save to Mac…").
							Disabled(func() bool { return c.view.Get().Activity != nil }).
							OnClick(func() { c.triggerMediaExport(vid) }).
							Children(func() { ui.Icon(iconDownload).Style(s.Of(s.Width(13), s.Height(13))) })
						ui.Show(func() bool {
							st := c.view.Get()
							return st.FullManageEnable && st.SafetyMode.CanDelete()
						}, func() {
							ui.Button("").Style(rowActionBtnStyle).Label("Delete video").Tooltip("Delete Video…").
								Disabled(func() bool { return c.view.Get().Activity != nil }).
								OnClick(func() { c.requestDeleteMedia(vid) }).
								Children(func() { ui.Icon(iconTrash).Style(s.Of(s.Width(13), s.Height(13), s.TextColor(s.Palette.Danger))) })
						}, nil)
					})
				}
			}).Sort(c.videoSort).
				RowLabel(func(v model.MediaFile) string { return v.FileName }).
				Label("Videos").
				Style(s.Grow(1))
		})
	})
}

func buildMediaDeleteDialog(c *Controller) {
	ui.AlertDialog(c.mediaDeleteOpen, "Delete from Zune?",
		func() string {
			m := c.mediaDeleteTarget.Get()
			if m == nil {
				return ""
			}
			return fmt.Sprintf("Delete '%s' from your Zune? This can't be undone.", m.FileName)
		},
		ui.AlertButton{Label: "Cancel", OnClick: func() { c.mediaDeleteTarget.Set(nil) }},
		ui.AlertButton{Label: "Delete", Destructive: true, OnClick: func() { c.confirmDeleteMedia() }},
	)
}
