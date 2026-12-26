package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func buildEditDialogs(c *Controller) {
	// Full Manage unlock confirmation dialog
	ui.Dialog(c.fullManageConfirmOpen, func(panel ui.Element) {
		panel.Label("Enable Full Manage?").Style(s.Of(s.Width(460), dialogPanelStyle))
		ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(10))).Children(func() {
			ui.Box().Style(s.Of(
				s.Width(32), s.Height(32), s.Radius(8),
				s.Background(s.Palette.Warning.Alpha(0.14)),
				s.Align(s.Center), s.Justify(s.Center),
				s.NoShrink(true),
			)).Children(func() {
				ui.Icon(iconUnlock).Style(s.Of(s.Width(16), s.Height(16), s.TextColor(s.Palette.Warning)))
			})
			ui.Column().Style(s.Gap(1)).Children(func() {
				ui.Text("Enable Full Manage Mode").Style(s.Of(s.FontSize(17), s.FontWeight(s.Semibold)))
				ui.Text("Unlocks editing, overwrite, playlists, media, and delete.").
					Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
			})
		})
		ui.Text("Changes modify your Zune immediately after confirmation. Any uncertain device error stops the batch and drops back to Read-Only until you reconnect and rescan.").
			Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
		ui.Checkbox(c.fullManageAck, "I confirmed device model, firmware 3.3, power, and a verified backup")
		ui.Row().Style(s.Of(s.Gap(8), s.Justify(s.End))).Children(func() {
			ui.Button("Cancel").OnClick(func() { c.fullManageConfirmOpen.Set(false) })
			ui.PrimaryButton("Enable Full Manage").
				Disabled(func() bool { return !c.fullManageAck.Get() }).
				OnClick(func() { c.confirmUnlockFullManage() })
		})
	})

	// Track metadata editor (single or batch)
	ui.Dialog(c.trackEditOpen, func(panel ui.Element) {
		panel.Label("Edit Track Info").Style(s.Of(s.Width(440), dialogPanelStyle))
		title := "Edit Track Info"
		if c.trackEditIsBatch {
			title = fmt.Sprintf("Edit %d Tracks", len(c.trackEditIDs))
		}
		ui.Text(title).Style(s.Of(s.FontSize(17), s.FontWeight(s.Semibold)))

		if !c.trackEditIsBatch {
			editField("Title", c.trackEditTitle, "Track title", true)
		}
		editField("Artist", c.trackEditArtist, func() string {
			if c.trackEditIsBatch {
				return "Leave blank to keep unchanged"
			}
			return "Artist"
		}(), c.trackEditIsBatch)
		editField("Album", c.trackEditAlbum, func() string {
			if c.trackEditIsBatch {
				return "Leave blank to keep unchanged"
			}
			return "Album"
		}(), false)
		editField("Genre", c.trackEditGenre, func() string {
			if c.trackEditIsBatch {
				return "Leave blank to keep unchanged"
			}
			return "Genre"
		}(), false)
		if !c.trackEditIsBatch {
			editField("Track #", c.trackEditNumber, "0", false)
		}

		ui.Row().Style(s.Of(s.Gap(8), s.Justify(s.End))).Children(func() {
			ui.Button("Cancel").OnClick(func() { c.trackEditOpen.Set(false) })
			ui.PrimaryButton("Save").
				Disabled(func() bool {
					return !c.trackEditIsBatch && strings.TrimSpace(c.trackEditTitle.Get()) == ""
				}).
				OnClick(func() { c.submitEditTracks() })
		})
	})

	// Album metadata editor (rename / album artist)
	ui.Dialog(c.albumEditOpen, func(panel ui.Element) {
		panel.Label("Edit Album").Style(s.Of(s.Width(420), dialogPanelStyle))
		ui.Text("Edit Album").Style(s.Of(s.FontSize(17), s.FontWeight(s.Semibold)))
		editField("Album Name", c.albumEditName, "Album name", true)
		editField("Album Artist", c.albumEditArtist, "Album artist", false)
		ui.Row().Style(s.Of(s.Gap(8), s.Justify(s.End))).Children(func() {
			ui.Button("Cancel").OnClick(func() { c.albumEditOpen.Set(false) })
			ui.PrimaryButton("Save").
				Disabled(func() bool { return strings.TrimSpace(c.albumEditName.Get()) == "" }).
				OnClick(func() { c.submitEditAlbum() })
		})
	})

	// Group tracks into a new album object
	ui.Dialog(c.albumCreateOpen, func(panel ui.Element) {
		panel.Label("New Album").Style(s.Of(s.Width(420), dialogPanelStyle))
		ui.Text(fmt.Sprintf("Group %d Track(s) into Album", len(c.albumCreateIDs))).
			Style(s.Of(s.FontSize(17), s.FontWeight(s.Semibold)))
		editField("Album Name", c.albumCreateName, "Album name", true)
		editField("Album Artist", c.albumCreateArtist, "Album artist", false)
		ui.Row().Style(s.Of(s.Gap(8), s.Justify(s.End))).Children(func() {
			ui.Button("Cancel").OnClick(func() { c.albumCreateOpen.Set(false) })
			ui.PrimaryButton("Create Album").
				Disabled(func() bool { return strings.TrimSpace(c.albumCreateName.Get()) == "" }).
				OnClick(func() { c.submitCreateAlbum() })
		})
	})
}

func editField(label string, sig *ui.Signal[string], placeholder string, focus bool) {
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(4))).Children(func() {
		ui.Text(label).Style(s.Of(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted)))
		inp := ui.TextInput(sig).Placeholder(placeholder).Label(label)
		if focus {
			inp.Focus()
		}
	})
}
