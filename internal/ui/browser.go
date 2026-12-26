package ui

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gogozune/internal/model"
)

const (
	allArtistsKey = "__ALL_ARTISTS__"
	allAlbumsKey  = "__ALL_ALBUMS__"
	allGenresKey  = "__ALL_GENRES__"
)

type genreRowItem struct {
	key   string
	label string
	count int
	isAll bool
}

type artistRowItem struct {
	key   string
	label string
	count int
	isAll bool
}

type albumRowItem struct {
	key      string
	isAll    bool
	entry    model.AlbumEntry
	label    string
	subtitle string
	count    int
}

func albumKeyID(k model.AlbumKey) string {
	return k.Name + "\x1f" + k.AlbumArtist
}

// buildMainBrowser switches cleanly across the 5 sidebar pages.
func buildMainBrowser(c *Controller) {
	ui.Show(func() bool { return c.navPage.Get() == "artists" }, func() {
		ui.Show(func() bool { return c.albumViewMode.Get() == 0 }, func() {
			// Classic 3-column macOS browser: Artists | Albums | sortable Songs Table
			ui.Split(c.artistWidth, func() {
				buildArtistsColumn(c)
			}, func() {
				ui.Split(c.albumWidth, func() {
					buildAlbumsColumn(c)
				}, func() {
					buildSongsTable(c)
				}).Limits(ui.SplitLimits{FirstMin: 185, FirstMax: 340, SecondMin: 260}).
					Style(s.Of(s.Width(s.Fill), s.Height(s.Fill)))
			}).Limits(ui.SplitLimits{FirstMin: 145, FirstMax: 240, SecondMin: 460}).
				Style(s.Of(s.Width(s.Fill), s.Height(s.Fill)))
		}, func() {
			buildAlbumGridView(c)
		})
	}, nil)

	ui.Show(func() bool { return c.navPage.Get() == "genres" }, func() {
		ui.Split(c.artistWidth, func() {
			buildGenresColumn(c)
		}, func() {
			buildGenreSongsTable(c)
		}).Limits(ui.SplitLimits{FirstMin: 165, FirstMax: 280, SecondMin: 340}).
			Style(s.Of(s.Width(s.Fill), s.Height(s.Fill)))
	}, nil)

	ui.Show(func() bool { return c.navPage.Get() == "playlists" }, func() {
		ui.Split(c.albumWidth, func() {
			buildPlaylistsColumn(c)
		}, func() {
			buildPlaylistTracksView(c)
		}).Limits(ui.SplitLimits{FirstMin: 190, FirstMax: 320, SecondMin: 340}).
			Style(s.Of(s.Width(s.Fill), s.Height(s.Fill)))
	}, nil)

	ui.Show(func() bool { return c.navPage.Get() == "photos" }, func() {
		buildPhotosView(c)
	}, nil)

	ui.Show(func() bool { return c.navPage.Get() == "videos" }, func() {
		buildVideosView(c)
	}, nil)
}

func buildArtistsColumn(c *Controller) {
	artists := ui.NewMemoFunc(func() []artistRowItem {
		st := c.view.Get()
		if st.Index == nil {
			return nil
		}
		total, counts := st.Index.ArtistCounts(st.SearchText)
		rows := make([]artistRowItem, 0, len(counts)+1)
		rows = append(rows, artistRowItem{key: allArtistsKey, label: "All Artists", count: total, isAll: true})
		for _, ac := range counts {
			rows = append(rows, artistRowItem{key: ac.Name, label: ac.Name, count: ac.Count})
		}
		return rows
	}, nil)

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).Children(func() {
		columnHeader("ARTISTS", func() string {
			n := len(artists.Get())
			if n > 0 {
				n--
			}
			return fmt.Sprintf("%d", n)
		})
		ui.List(artists, func(it artistRowItem) string { return it.key }, func(it artistRowItem, r ui.ListRow) {
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(6, 12), s.Gap(6), s.Align(s.Center))).Children(func() {
				w := s.Regular
				if it.isAll {
					w = s.Medium
				}
				ui.Text(it.label).Style(s.Of(s.FontSize(12.5), s.FontWeight(w), s.SingleLine(true), s.Grow(1)))
				ui.Text(fmt.Sprintf("%d", it.count)).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true)))
			})
			if !it.isAll {
				r.Element().ContextMenu(func(m *ui.Menu) {
					m.Item("Save to Mac…").OnClick(func() {
						c.triggerExport(model.SelectArtist(it.label), false)
					})
					if c.view.Peek().SafetyMode.CanDelete() {
						m.Separator()
						m.Item("Delete from Zune…").OnClick(func() {
							c.requestDelete(model.SelectArtist(it.label))
						})
					}
				})
			}
		}).Select(c.artistSel).
			SelectionColor(s.Palette.Selection).
			SelectionTextColor(s.Palette.Text).
			RowLabel(func(it artistRowItem) string { return it.label }).
			Label("Artists").
			Style(s.Grow(1))
	})
}

func buildAlbumsColumn(c *Controller) {
	albums := ui.NewMemoFunc(func() []albumRowItem {
		st := c.view.Get()
		if st.Index == nil {
			return nil
		}
		var artist *string
		if st.HasArtist {
			a := st.SelectedArtist
			artist = &a
		}
		list := st.Index.Albums(artist, st.SearchText)
		rows := make([]albumRowItem, 0, len(list)+1)
		rows = append(rows, albumRowItem{key: allAlbumsKey, label: "All Albums", count: len(list), isAll: true})
		for _, e := range list {
			rows = append(rows, albumRowItem{
				key:      albumKeyID(e.Key),
				entry:    e,
				label:    e.Key.Name,
				subtitle: e.Key.AlbumArtist,
				count:    len(e.ItemIDs),
			})
		}
		return rows
	}, nil)

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).Children(func() {
		columnHeader("ALBUMS", func() string {
			n := len(albums.Get())
			if n > 0 {
				n--
			}
			return fmt.Sprintf("%d", n)
		})
		ui.List(albums, func(it albumRowItem) string { return it.key }, func(it albumRowItem, r ui.ListRow) {
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(6, 10), s.Gap(9), s.Align(s.Center))).Children(func() {
				if it.isAll {
					ui.Box().Style(s.Of(
						s.Width(34), s.Height(34), s.Radius(6),
						s.Background(s.Palette.Accent.Alpha(0.11)),
						s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
					)).Children(func() {
						ui.Icon(iconList).Style(s.Of(s.Width(14), s.Height(14), s.TextColor(s.Palette.Accent)))
					})
					ui.Text(it.label).Style(s.Of(s.FontSize(12.5), s.FontWeight(s.Medium), s.SingleLine(true), s.Grow(1)))
					ui.Badge(fmt.Sprintf("%d", it.count))
					return
				}
				buildAlbumArtBox(c, it.entry.AlbumObjectID, 36, 6)
				ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(1))).Children(func() {
					ui.Text(it.label).Style(s.Of(s.FontSize(12.5), s.FontWeight(s.Medium), s.SingleLine(true)))
					ui.Text(it.subtitle).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)))
				})
				ui.Text(fmt.Sprintf("%d", it.count)).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true)))
			})
			if !it.isAll {
				r.Element().ContextMenu(func(m *ui.Menu) {
					m.Item("Save to Mac…").OnClick(func() {
						c.triggerExport(model.SelectAlbum(it.entry.Key), false)
					})
					st := c.view.Peek()
					if st.FullManageEnable && st.SafetyMode.CanEditMetadata() {
						m.Separator()
						if it.entry.AlbumObjectID != nil {
							albID := *it.entry.AlbumObjectID
							m.Item("Edit Album…").OnClick(func() { c.openEditAlbum(it.entry) })
							m.Item("Set Cover Art…").OnClick(func() { c.triggerSetAlbumArt(albID) })
						} else {
							m.Item("Create Album Object…").OnClick(func() { c.openCreateAlbum(it.entry.ItemIDs) })
						}
					}
					if st.FullManageEnable && st.SafetyMode.CanDelete() {
						m.Separator()
						m.Item("Delete from Zune…").OnClick(func() {
							c.requestDelete(model.SelectAlbum(it.entry.Key))
						})
					}
				})
			}
		}).Select(c.albumKey).
			SelectionColor(s.Palette.Selection).
			SelectionTextColor(s.Palette.Text).
			RowLabel(func(it albumRowItem) string { return it.label }).
			Label("Albums").
			Style(s.Grow(1))
	})
}

func sortMediaItems(items []model.MediaItem, order ui.SortOrder) []model.MediaItem {
	out := slices.Clone(items)
	slices.SortStableFunc(out, func(a, b model.MediaItem) int {
		var d int
		switch order.Column {
		case "#":
			d = a.TrackNumber - b.TrackNumber
		case "Title":
			d = strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
		case "Artist":
			d = strings.Compare(strings.ToLower(a.Artist), strings.ToLower(b.Artist))
		case "Format":
			d = strings.Compare(string(a.Format), string(b.Format))
		case "Time":
			d = a.DurationMs - b.DurationMs
		default:
			if c := strings.Compare(strings.ToLower(a.Artist), strings.ToLower(b.Artist)); c != 0 {
				return c
			}
			if c := strings.Compare(strings.ToLower(a.Album), strings.ToLower(b.Album)); c != 0 {
				return c
			}
			return a.TrackNumber - b.TrackNumber
		}
		if order.Descending {
			return -d
		}
		return d
	})
	return out
}

func buildSongsTable(c *Controller) {
	items := ui.NewMemoFunc(func() []model.MediaItem {
		st := c.view.Get()
		if st.Index == nil {
			return nil
		}
		var artist *string
		if st.HasArtist {
			a := st.SelectedArtist
			artist = &a
		}
		var album *model.AlbumKey
		if st.HasAlbum {
			k := st.SelectedAlbum
			album = &k
		}
		return sortMediaItems(st.Index.Items(artist, album, st.SearchText), c.songSort.Get())
	}, nil)

	cols := []ui.TableColumn{
		{Title: "#", Width: 40, Align: s.End, Sortable: true},
		{Title: "Title", Sortable: true},
		{Title: "Format", Width: 66, Align: s.Center, Sortable: true},
		{Title: "Time", Width: 60, Align: s.End, Sortable: true},
	}

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).Children(func() {
		tb := ui.Table(items, func(it model.MediaItem) uint32 { return it.ID }, cols, func(it model.MediaItem, col int) {
			switch col {
			case 0:
				trk := "–"
				if it.TrackNumber > 0 {
					trk = fmt.Sprintf("%d", it.TrackNumber)
				}
				ui.Text(trk).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
			case 1:
				ui.Text(it.Title).Style(s.Of(s.FontSize(12.5), s.SingleLine(true)))
			case 2:
				ui.Text(strings.ToUpper(string(it.Format))).Style(formatPill)
			case 3:
				ui.Text(formatDuration(it.DurationMs)).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
			}
		}).Sort(c.songSort).SelectMany(c.songSel).
			RowLabel(func(it model.MediaItem) string { return it.Title }).
			Label("Songs").
			Style(s.Grow(1))
		attachSongContextMenu(c, tb.Rows)
	})
}

func attachSongContextMenu(c *Controller, rows *ui.ListElement[model.MediaItem, uint32]) {
	rows.ContextMenu(func(m *ui.Menu) {
		ids := c.songSel.PeekKeys()
		if len(ids) == 0 {
			return
		}
		m.Item("Save to Mac…").OnClick(func() {
			c.triggerExport(model.SelectItems(ids...), false)
		})
		st := c.view.Peek()
		if st.FullManageEnable && st.SafetyMode.CanEditMetadata() {
			m.Separator()
			m.Item("Edit Info…").OnClick(func() { c.openEditTracks(ids) })
			m.Item("Group into New Album…").OnClick(func() { c.openCreateAlbum(ids) })
		}
		if st.FullManageEnable && st.SafetyMode.CanManagePlaylists() && st.Index != nil && len(ids) == 1 {
			if pls := st.Index.Playlists(""); len(pls) > 0 {
				m.Submenu("Add to Playlist", func(sub *ui.Menu) {
					for _, p := range pls {
						plID := p.ID
						sub.Item(p.Name).OnClick(func() {
							c.addSongToPlaylist(plID, ids[0])
						})
					}
				})
			}
		}
		if st.FullManageEnable && st.SafetyMode.CanDelete() {
			m.Separator()
			m.Item("Delete from Zune…").OnClick(func() {
				c.requestDelete(model.SelectItems(ids...))
			})
		}
	})
}

func buildAlbumGridView(c *Controller) {
	albums := ui.NewMemoFunc(func() []model.AlbumEntry {
		st := c.view.Get()
		if st.Index == nil {
			return nil
		}
		var artist *string
		if st.HasArtist {
			a := st.SelectedArtist
			artist = &a
		}
		return st.Index.Albums(artist, st.SearchText)
	}, nil)

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).Children(func() {
		ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Height(34), s.NoShrink(true),
			s.Padding(0, 16), s.Align(s.Center), s.Gap(8),
			s.Background(s.Palette.Surface),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
		)).Children(func() {
			ui.Text("ALBUMS").Style(columnTitleStyle)
			ui.Badge(func() string { return fmt.Sprintf("%d", len(albums.Get())) })
			ui.Spacer()
			ui.Show(func() bool { return c.view.Get().HasAlbum }, func() {
				ui.Button("Show All").Style(s.Height(24)).OnClick(func() {
					c.albumKey.Set("")
				})
			}, nil)
		})

		ui.GridView(albums, func(e model.AlbumEntry) string { return albumKeyID(e.Key) }, func(e model.AlbumEntry, _ ui.ListRow) {
			key := albumKeyID(e.Key)
			card := ui.Column().Style(s.Of(
				gridCardStyle,
				s.Width(s.Fill),
				s.Height(s.Fill),
				s.Cursor(s.CursorPointer),
				s.Dynamic(func() s.Attr {
					if c.albumKey.Get() == key {
						return s.BorderColor(s.Palette.Accent)
					}
					return s.Attr{}
				}),
			)).OnClick(func() {
				if c.albumKey.Peek() == key {
					c.albumKey.Set("")
				} else {
					c.albumKey.Set(key)
					c.albumViewMode.Set(0)
				}
			})
			card.ContextMenu(func(m *ui.Menu) {
				m.Item("Open tracks").OnClick(func() {
					c.albumKey.Set(key)
					c.albumViewMode.Set(0)
				})
				m.Item("Save to Mac…").OnClick(func() {
					c.triggerExport(model.SelectAlbum(e.Key), false)
				})
				st := c.view.Peek()
				if st.FullManageEnable && st.SafetyMode.CanEditMetadata() {
					m.Separator()
					if e.AlbumObjectID != nil {
						albID := *e.AlbumObjectID
						m.Item("Edit Album…").OnClick(func() { c.openEditAlbum(e) })
						m.Item("Set Cover Art…").OnClick(func() { c.triggerSetAlbumArt(albID) })
					} else {
						m.Item("Create Album Object…").OnClick(func() { c.openCreateAlbum(e.ItemIDs) })
					}
				}
				if st.FullManageEnable && st.SafetyMode.CanDelete() {
					m.Separator()
					m.Item("Delete from Zune…").OnClick(func() {
						c.requestDelete(model.SelectAlbum(e.Key))
					})
				}
			})
			card.Children(func() {
				buildAlbumArtFill(c, e.AlbumObjectID, 7)
				ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(2), s.NoShrink(true))).Children(func() {
					ui.Text(e.Key.Name).Style(s.Of(s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true)))
					ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(4))).Children(func() {
						ui.Text(e.Key.AlbumArtist).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1)))
						ui.Text(fmt.Sprintf("%d", len(e.ItemIDs))).Style(formatPill)
					})
				})
			})
		}).CellSize(164, 212).
			ItemLabel(func(e model.AlbumEntry) string { return e.Key.Name }).
			Label("Albums grid").
			Style(s.Of(s.Grow(1), s.Padding(16), s.Gap(14)))
	})
}

func buildGenresColumn(c *Controller) {
	genres := ui.NewMemoFunc(func() []genreRowItem {
		st := c.view.Get()
		if st.Index == nil {
			return nil
		}
		total, counts := st.Index.GenreCounts(st.SearchText)
		rows := make([]genreRowItem, 0, len(counts)+1)
		rows = append(rows, genreRowItem{key: allGenresKey, label: "All Genres", count: total, isAll: true})
		for _, gc := range counts {
			rows = append(rows, genreRowItem{key: gc.Name, label: gc.Name, count: gc.Count})
		}
		return rows
	}, nil)

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).Children(func() {
		columnHeader("GENRES", func() string {
			n := len(genres.Get())
			if n > 0 {
				n--
			}
			return fmt.Sprintf("%d", n)
		})
		ui.List(genres, func(it genreRowItem) string { return it.key }, func(it genreRowItem, _ ui.ListRow) {
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(6, 12), s.Gap(6), s.Align(s.Center))).Children(func() {
				w := s.Regular
				if it.isAll {
					w = s.Medium
				}
				ui.Text(it.label).Style(s.Of(s.FontSize(12.5), s.FontWeight(w), s.SingleLine(true), s.Grow(1)))
				ui.Text(fmt.Sprintf("%d", it.count)).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true)))
			})
		}).Select(c.genreSel).
			SelectionColor(s.Palette.Selection).
			SelectionTextColor(s.Palette.Text).
			RowLabel(func(it genreRowItem) string { return it.label }).
			Label("Genres").
			Style(s.Grow(1))
	})
}

func buildGenreSongsTable(c *Controller) {
	items := ui.NewMemoFunc(func() []model.MediaItem {
		st := c.view.Get()
		if st.Index == nil {
			return nil
		}
		var g *string
		if sel := c.genreSel.Get(); sel != "" && sel != allGenresKey {
			g = &sel
		}
		return sortMediaItems(st.Index.ItemsByGenre(g, st.SearchText), c.genreSort.Get())
	}, nil)

	cols := []ui.TableColumn{
		{Title: "#", Width: 40, Align: s.End, Sortable: true},
		{Title: "Title", Sortable: true},
		{Title: "Artist", Width: 160, Sortable: true},
		{Title: "Format", Width: 66, Align: s.Center, Sortable: true},
		{Title: "Time", Width: 60, Align: s.End, Sortable: true},
	}

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).Children(func() {
		tb := ui.Table(items, func(it model.MediaItem) uint32 { return it.ID }, cols, func(it model.MediaItem, col int) {
			switch col {
			case 0:
				trk := "–"
				if it.TrackNumber > 0 {
					trk = fmt.Sprintf("%d", it.TrackNumber)
				}
				ui.Text(trk).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
			case 1:
				ui.Text(it.Title).Style(s.Of(s.FontSize(12.5), s.SingleLine(true)))
			case 2:
				ui.Text(it.Artist).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)))
			case 3:
				ui.Text(strings.ToUpper(string(it.Format))).Style(formatPill)
			case 4:
				ui.Text(formatDuration(it.DurationMs)).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
			}
		}).Sort(c.genreSort).SelectMany(c.songSel).
			RowLabel(func(it model.MediaItem) string { return it.Title }).
			Label("Genre songs").
			Style(s.Grow(1))
		attachSongContextMenu(c, tb.Rows)
	})
}

func buildPlaylistsColumn(c *Controller) {
	pls := ui.NewMemoFunc(func() []model.PlaylistObject {
		st := c.view.Get()
		if st.Index == nil {
			return nil
		}
		return st.Index.Playlists(st.SearchText)
	}, nil)

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).Children(func() {
		ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Height(32), s.NoShrink(true),
			s.Padding(0, 10, 0, 12), s.Gap(6), s.Align(s.Center),
			s.Background(s.Palette.Surface),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
		)).Children(func() {
			ui.Text("PLAYLISTS").Style(columnTitleStyle)
			ui.Spacer()
			ui.Show(func() bool {
				st := c.view.Get()
				return st.FullManageEnable && st.SafetyMode.CanManagePlaylists()
			}, func() {
				ui.Button("").Style(rowActionBtnStyle).Label("New playlist").Tooltip("New playlist").
					Disabled(func() bool { return c.view.Get().Activity != nil }).
					OnClick(func() { c.openCreatePlaylist() }).
					Children(func() {
						ui.Icon(iconPlus).Style(s.Of(s.Width(13), s.Height(13)))
					})
			}, nil)
		})
		ui.List(pls, func(p model.PlaylistObject) uint32 { return p.ID }, func(p model.PlaylistObject, r ui.ListRow) {
			pl := p
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(7, 12), s.Gap(8), s.Align(s.Center))).Children(func() {
				ui.Icon(iconList).Style(s.Of(s.Width(13), s.Height(13), s.TextColor(s.Palette.Accent)))
				ui.Text(pl.Name).Style(s.Of(s.FontSize(12.5), s.SingleLine(true), s.Grow(1)))
				ui.Text(fmt.Sprintf("%d", len(pl.ItemIDs))).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true)))
			})
			r.Element().ContextMenu(func(m *ui.Menu) {
				st := c.view.Peek()
				if st.FullManageEnable && st.SafetyMode.CanManagePlaylists() {
					m.Item("Add Tracks…").OnClick(func() { c.openAddTracksToPlaylist(pl) })
					m.Item("Rename…").OnClick(func() { c.openRenamePlaylist(pl) })
					m.Separator()
				}
				m.Item("Save playlist tracks to Mac…").OnClick(func() {
					if st.Index == nil {
						return
					}
					items := st.Index.PlaylistItems(pl.ID, "")
					ids := make([]uint32, len(items))
					for i, it := range items {
						ids[i] = it.ID
					}
					if len(ids) > 0 {
						c.triggerExport(model.SelectItems(ids...), false)
					}
				})
				if st.FullManageEnable && st.SafetyMode.CanDelete() {
					m.Separator()
					m.Item("Delete Playlist…").OnClick(func() { c.requestDeletePlaylist(pl) })
				}
			})
		}).Select(c.playlistSel).
			SelectionColor(s.Palette.Selection).
			SelectionTextColor(s.Palette.Text).
			RowLabel(func(p model.PlaylistObject) string { return p.Name }).
			Label("Playlists").
			Style(s.Grow(1)).
			Children(func() {
				ui.Column().Style(s.Of(s.Padding(16, 12), s.Gap(4))).Children(func() {
					ui.Text("No playlists on Zune").Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
				})
			})
	})
}

func buildPlaylistTracksView(c *Controller) {
	items := ui.NewMemoFunc(func() []model.MediaItem {
		st := c.view.Get()
		pid := c.playlistSel.Get()
		if st.Index == nil || pid == 0 {
			return nil
		}
		return st.Index.PlaylistItems(pid, st.SearchText)
	}, nil)

	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).Children(func() {
		ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Height(32), s.NoShrink(true),
			s.Padding(0, 12), s.Gap(6), s.Align(s.Center),
			s.Background(s.Palette.Surface),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
		)).Children(func() {
			ui.Text("TRACK ORDER").Style(columnTitleStyle)
			ui.Badge(func() string { return fmt.Sprintf("%d", len(items.Get())) })
			ui.Spacer()
			ui.Show(func() bool {
				st := c.view.Get()
				return c.playlistSel.Get() > 0 && st.FullManageEnable && st.SafetyMode.CanManagePlaylists()
			}, func() {
				ui.Button("Add Tracks…").Style(s.Height(22)).OnClick(func() {
					if pl, ok := c.currentPlaylist(c.playlistSel.Peek()); ok {
						c.openAddTracksToPlaylist(pl)
					}
				})
				ui.Button("Rename…").Style(s.Height(22)).OnClick(func() {
					if pl, ok := c.currentPlaylist(c.playlistSel.Peek()); ok {
						c.openRenamePlaylist(pl)
					}
				})
				ui.Button("Delete…").Style(s.Of(s.Height(22), s.TextColor(s.Palette.Danger))).OnClick(func() {
					if pl, ok := c.currentPlaylist(c.playlistSel.Peek()); ok {
						c.requestDeletePlaylist(pl)
					}
				})
			}, nil)
		})

		ui.List(items, func(it model.MediaItem) uint32 { return it.ID }, func(it model.MediaItem, lr ui.ListRow) {
			ui.Row().Group().Style(s.Of(
				s.Width(s.Fill), s.Padding(7, 14), s.Gap(10), s.Align(s.Center),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
			)).Children(func() {
				ui.Text(func() string { return fmt.Sprintf("%2d", lr.Index()+1) }).
					Style(s.Of(s.Width(22), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.End), s.NoShrink(true)))
				ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(1))).Children(func() {
					ui.Text(it.Title).Style(s.Of(s.FontSize(12.5), s.SingleLine(true)))
					ui.Text(it.Artist + " — " + it.Album).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)))
				})
				ui.Show(func() bool {
					st := c.view.Get()
					return st.FullManageEnable && st.SafetyMode.CanManagePlaylists()
				}, func() {
					ui.Row().Style(rowActionsReveal).Children(func() {
						ui.Button("↑").Label("Move up").Style(rowActionBtnStyle).
							Disabled(func() bool { return lr.Index() == 0 }).
							OnClick(func() { c.movePlaylistTrack(c.playlistSel.Peek(), lr.Index(), -1) })
						ui.Button("↓").Label("Move down").Style(rowActionBtnStyle).
							Disabled(func() bool { return lr.Index() >= len(items.Peek())-1 }).
							OnClick(func() { c.movePlaylistTrack(c.playlistSel.Peek(), lr.Index(), 1) })
						ui.Button("").Label("Remove from playlist").Style(rowActionBtnStyle).
							OnClick(func() { c.removePlaylistTrack(c.playlistSel.Peek(), lr.Index()) }).
							Children(func() { ui.Icon(iconX).Style(s.Of(s.Width(11), s.Height(11))) })
					})
				}, nil)
				ui.Text(strings.ToUpper(string(it.Format))).Style(formatPill)
				ui.Text(formatDuration(it.DurationMs)).Style(s.Of(s.Width(42), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.End), s.NoShrink(true)))
			})
			lr.Element().ContextMenu(func(m *ui.Menu) {
				m.Item("Save to Mac…").OnClick(func() {
					c.triggerExport(model.SelectItems(it.ID), false)
				})
			})
		}).RowLabel(func(it model.MediaItem) string { return it.Title }).
			Label("Playlist tracks").
			Style(s.Grow(1)).
			Children(func() {
				ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8))).Children(func() {
					ui.Icon(iconList).Style(s.Of(s.Width(24), s.Height(24), s.TextColor(s.Palette.TextMuted)))
					ui.Text(func() string {
						if c.playlistSel.Get() == 0 {
							return "Select a playlist"
						}
						return "Playlist is empty"
					}).Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted)))
				})
			})
	})
}

func buildAlbumArtFill(c *Controller, albumObjectID *uint32, radius float32) {
	frame := s.Of(
		s.Width(s.Fill),
		s.Grow(1),
		s.MinHeight(120),
		s.Radius(radius),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Overflow(s.Clip),
	)
	if albumObjectID == nil {
		ui.Box().Style(frame).Children(func() {
			ui.Icon(iconMusic).Style(s.Of(s.Width(36), s.Height(36), s.TextColor(s.Palette.TextMuted)))
		})
		return
	}
	id := *albumObjectID
	ui.Box().Style(frame).Children(func() {
		ui.Show(func() bool {
			_ = c.artBump.Get()
			return c.loadAlbumArt(id) != nil
		}, func() {
			bm := c.loadAlbumArt(id)
			if bm != nil {
				ui.Image(bm).Fit(ui.Cover).Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).
					ContentTransition(ui.ContentTransition{Animation: ui.Smooth})
			}
		}, func() {
			ui.Icon(iconMusic).Style(s.Of(s.Width(36), s.Height(36), s.TextColor(s.Palette.TextMuted)))
		})
	})
}

func buildAlbumArtBox(c *Controller, albumObjectID *uint32, size, radius float32) {
	frame := s.Of(
		s.Width(size),
		s.Height(size),
		s.Radius(radius),
		s.NoShrink(true),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Overflow(s.Clip),
	)
	if albumObjectID == nil {
		ui.Box().Style(frame).Children(func() {
			ui.Icon(iconMusic).Style(s.Of(s.Width(size*0.36), s.Height(size*0.36), s.TextColor(s.Palette.TextMuted)))
		})
		return
	}
	id := *albumObjectID
	ui.Box().Style(frame).Children(func() {
		ui.Show(func() bool {
			_ = c.artBump.Get()
			return c.loadAlbumArt(id) != nil
		}, func() {
			bm := c.loadAlbumArt(id)
			if bm != nil {
				ui.Image(bm).Fit(ui.Cover).Style(s.Of(s.Width(size), s.Height(size))).
					ContentTransition(ui.ContentTransition{Animation: ui.Smooth})
			}
		}, func() {
			ui.Icon(iconMusic).Style(s.Of(s.Width(size*0.36), s.Height(size*0.36), s.TextColor(s.Palette.TextMuted)))
		})
	})
}

func columnHeader(title string, count func() string) {
	ui.Row().Style(s.Of(
		s.Width(s.Fill),
		s.Height(32),
		s.NoShrink(true),
		s.Padding(0, 12),
		s.Gap(6),
		s.Align(s.Center),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	)).Children(func() {
		ui.Text(title).Style(columnTitleStyle)
		ui.Badge(count)
	})
}

func formatDuration(ms int) string {
	if ms <= 0 {
		return ""
	}
	total := ms / 1000
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}
