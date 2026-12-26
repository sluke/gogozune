package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gogozune/internal/model"
)

// styledSegmented builds a cohesive translucent segmented control using MyGo's
// headless SegmentedBase so it blends seamlessly in both Light and Dark modes.
func styledSegmented(selected *ui.Signal[int], label string, labels ...string) ui.Element {
	seg := ui.SegmentedBase(selected)
	seg.Group.Label(label).Style(segTrackStyle).Children(func() {
		for _, text := range labels {
			t := text
			item := seg.Segment().Style(segItemStyle).Label(t)
			item.Children(func() {
				ui.Text(t).Style(s.SingleLine(true))
			})
		}
	})
	return seg.Group
}

func buildPlaylistDialogs(c *Controller) {
	ui.Dialog(c.plCreateOpen, func(panel ui.Element) {
		panel.Label("New Playlist").Style(s.Of(s.Width(400), dialogPanelStyle))
		ui.Text("New Playlist").Style(s.Of(s.FontSize(17), s.FontWeight(s.Semibold)))
		ui.TextInput(c.plCreateName).
			Placeholder("Playlist name").
			OnSubmit(func() { c.submitCreatePlaylist() }).
			Label("Playlist name").
			Focus()
		ui.Row().Style(s.Of(s.Gap(8), s.Justify(s.End))).Children(func() {
			ui.Button("Cancel").OnClick(func() { c.plCreateOpen.Set(false) })
			ui.PrimaryButton("Create").
				Disabled(func() bool { return strings.TrimSpace(c.plCreateName.Get()) == "" }).
				OnClick(func() { c.submitCreatePlaylist() })
		})
	})

	ui.Dialog(c.plRenameOpen, func(panel ui.Element) {
		panel.Label("Rename Playlist").Style(s.Of(s.Width(400), dialogPanelStyle))
		ui.Text("Rename Playlist").Style(s.Of(s.FontSize(17), s.FontWeight(s.Semibold)))
		ui.TextInput(c.plRenameName).
			Placeholder("Playlist name").
			OnSubmit(func() { c.submitRenamePlaylist() }).
			Label("Playlist name").
			Focus()
		ui.Row().Style(s.Of(s.Gap(8), s.Justify(s.End))).Children(func() {
			ui.Button("Cancel").OnClick(func() { c.plRenameOpen.Set(false) })
			ui.PrimaryButton("Save").
				Disabled(func() bool { return strings.TrimSpace(c.plRenameName.Get()) == "" }).
				OnClick(func() { c.submitRenamePlaylist() })
		})
	})

	ui.Dialog(c.plAddTracksOpen, func(panel ui.Element) {
		panel.Label("Add Tracks to Playlist").Style(s.Of(s.Width(480), dialogPanelStyle))
		ui.Text("Add Tracks to Playlist").Style(s.Of(s.FontSize(17), s.FontWeight(s.Semibold)))

		st := c.view.Peek()
		var allItems []model.MediaItem
		if st.Index != nil {
			allItems = st.Index.Items(nil, nil, "")
		}

		ui.ScrollView().Style(s.Of(s.MaxHeight(280), s.Width(s.Fill))).Children(func() {
			ui.Column().Style(s.Gap(3)).Children(func() {
				for _, item := range allItems {
					it := item
					ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Padding(7, 10), s.Radius(7), s.Gap(10), s.Align(s.Center),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Dynamic(func() s.Attr {
							if c.plAddTracksSet.Has(it.ID) {
								return s.Background(s.Palette.Selection)
							}
							return s.Attr{}
						}),
					)).OnClick(func() {
						c.plAddTracksSet.Toggle(it.ID)
					}).Children(func() {
						ui.Box().Style(s.Of(
							s.Width(16), s.Height(16), s.Radius(4),
							s.BorderWidth(1), s.BorderColor(s.Palette.BorderStrong),
							s.Align(s.Center), s.Justify(s.Center),
							s.NoShrink(true),
							s.Dynamic(func() s.Attr {
								if c.plAddTracksSet.Has(it.ID) {
									return s.Of(s.Background(s.Palette.Accent), s.BorderColor(s.Palette.Accent))
								}
								return s.Attr{}
							}),
						)).Children(func() {
							ui.Show(func() bool { return c.plAddTracksSet.Has(it.ID) }, func() {
								ui.Icon(iconCheck).Style(s.Of(s.Width(11), s.Height(11), s.TextColor(s.Palette.AccentText)))
							}, nil)
						})
						ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(1))).Children(func() {
							ui.Text(it.Title).Style(s.Of(s.FontSize(12.5), s.SingleLine(true)))
							ui.Text(it.Artist + " — " + it.Album).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)))
						})
					})
				}
			})
		})

		ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
			ui.Text(func() string {
				return fmt.Sprintf("%d selected", c.plAddTracksSet.Len())
			}).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
			ui.Spacer()
			ui.Button("Cancel").OnClick(func() { c.plAddTracksOpen.Set(false) })
			ui.PrimaryButton("Add Selected").
				Disabled(func() bool { return c.plAddTracksSet.Len() == 0 }).
				OnClick(func() { c.submitAddTracksToPlaylist() })
		})
	})

	ui.AlertDialog(c.plDeleteOpen, "Delete playlist?",
		func() string {
			p := c.plDeleteTarget.Get()
			if p == nil {
				return ""
			}
			return fmt.Sprintf("Delete '%s' from your Zune? The songs themselves will NOT be deleted.", p.Name)
		},
		ui.AlertButton{Label: "Cancel", OnClick: func() { c.plDeleteTarget.Set(nil) }},
		ui.AlertButton{Label: "Delete Playlist", Destructive: true, OnClick: func() { c.confirmDeletePlaylist() }},
	)
}
