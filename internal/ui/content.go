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

// RootView builds the Gogozune window using MyGo's native Sidebar, Breadcrumbs,
// Table, GridView, VibrancySidebar, and refined zinc/sky palette.
func RootView(c *Controller) func() {
	return func() {
		ctx := ui.Current()
		c.SetPost(ctx.Post)
		c.toastFn = ctx.Toast

		lightTheme, darkTheme := buildThemes()
		ctx.SetThemes(lightTheme, darkTheme)

		vibrant := ctx.Vibrancy()
		bar := ctx.TitleBar()
		ctx.Root().Style(s.Dynamic(func() s.Attr {
			if vibrant.Get() {
				return clearBg
			}
			return s.Attr{}
		}))

		// Keyboard shortcuts
		ui.Shortcut(0, ui.KeyDelete, func() {
			st := c.view.Peek()
			if !st.FullManageEnable || !st.SafetyMode.CanDelete() {
				return
			}
			if ids := c.songSel.PeekKeys(); len(ids) > 0 {
				c.requestDelete(model.SelectItems(ids...))
			}
		})
		ui.Shortcut(0, ui.KeyBackspace, func() {
			st := c.view.Peek()
			if !st.FullManageEnable || !st.SafetyMode.CanDelete() {
				return
			}
			if ids := c.songSel.PeekKeys(); len(ids) > 0 {
				c.requestDelete(model.SelectItems(ids...))
			}
		})

		ui.Watch(func() string { return c.navPage.Get() }, func(p, _ string) {
			c.setNavPage(p)
		})

		ui.Watch(func() string { return c.search.Get() }, func(q, _ string) {
			c.Store.SetSearchText(q)
		})

		// Keep artist / album selection synced to Store.
		ui.Watch(func() string { return c.artistSel.Get() }, func(k, _ string) {
			if k == "" || k == allArtistsKey {
				c.Store.SetSelectedArtist("", false)
			} else {
				c.Store.SetSelectedArtist(k, true)
			}
			c.albumKey.Set("")
			c.songSel.Clear()
		})
		ui.Watch(func() string { return c.albumKey.Get() }, func(k, _ string) {
			if k == "" || k == allAlbumsKey {
				c.Store.SetSelectedAlbum(model.AlbumKey{}, false)
				c.songSel.Clear()
				return
			}
			parts := strings.SplitN(k, "\x1f", 2)
			if len(parts) == 2 {
				c.Store.SetSelectedAlbum(model.AlbumKey{Name: parts[0], AlbumArtist: parts[1]}, true)
			}
			c.songSel.Clear()
		})

		shell := ui.Row().Style(s.Of(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Align(s.Stretch),
			s.Dynamic(func() s.Attr {
				if c.dropOver.Get() {
					return s.Of(s.BorderWidth(2), s.BorderColor(s.Palette.Accent))
				}
				return s.Attr{}
			}),
		)).OnFileDragOver(func(over bool) {
			c.dropOver.Set(over && c.view.Peek().Phase == store.PhaseReady)
		}).OnFileDrop(func(files []string) {
			c.dropOver.Set(false)
			st := c.view.Peek()
			if st.Phase != store.PhaseReady {
				return
			}
			switch c.mediaSection.Peek() {
			case 1:
				if st.FullManageEnable && st.SafetyMode.CanAddMedia() {
					go c.Store.AddPictures(c.ctx, files)
				}
			case 2:
				if st.FullManageEnable && st.SafetyMode.CanAddMedia() {
					go c.Store.AddVideos(c.ctx, files)
				}
			default:
				c.startAdd(files)
			}
		})

		// Sliding translucent sidebar (mirrors MyGo's official vibrancy example)
		sideClip := s.Of(
			s.Direction(s.Horizontal),
			s.Width(leftRailWidth),
			s.NoShrink(true),
			s.Align(s.Stretch),
			s.Overflow(s.Clip),
			ui.Animate(slideTr),
		)

		shell.Children(func() {
			ui.Show(func() bool { return c.view.Get().Phase == store.PhaseReady }, func() {
				ui.Row().Style(s.Dynamic(func() s.Attr {
					if c.sidebarCollapsed.Get() {
						return s.Of(sideClip, s.Width(0))
					}
					return sideClip
				})).Children(func() {
					buildAppSidebar(c, vibrant)
				})
				ui.Show(func() bool { return !c.sidebarCollapsed.Get() }, func() {
					ui.Box().Style(vLine)
				}, nil)
			}, nil)

			// Main workspace pane
			ui.Column().Style(s.Of(
				s.Grow(1),
				s.MinWidth(0),
				s.Height(s.Fill),
				s.Dynamic(func() s.Attr {
					if c.view.Get().Phase != store.PhaseReady && vibrant.Get() {
						return clearBg
					}
					return opaqueBg
				}),
			)).Children(func() {
				buildUnifiedTitleBar(c, bar)
				ui.Box().Style(hLine)

				// Center content area
				ui.Box().Style(s.Of(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))).Children(func() {
					ui.Show(func() bool { return c.view.Get().Phase == store.PhaseWaitingForDevice }, func() { buildWaitingView() }, nil)
					ui.Show(func() bool { return c.view.Get().Phase == store.PhaseConnecting }, func() { buildConnectingView(c) }, nil)
					ui.Show(func() bool { return c.view.Get().Phase == store.PhaseReady }, func() { buildMainBrowser(c) }, nil)
					ui.Show(func() bool { return c.view.Get().Phase == store.PhaseStuck }, func() { buildStuckView() }, nil)
					ui.Show(func() bool { return c.view.Get().Phase == store.PhaseFailed }, func() { buildFailedView(c) }, nil)
				})

				// Bottom inspector drawers
				buildActivityBar(c)
				buildSummaryBar(c, ctx)
				buildFooter(c)
			})
		})

		// Modal dialogs & alerts
		buildFlowDialogs(c)
		buildEditDialogs(c)
		buildPlaylistDialogs(c)
		buildMediaDeleteDialog(c)
		buildAlertDialogs(c)
	}
}

func buildAppSidebar(c *Controller, vibrant ui.Reader[bool]) {
	songCount := func() string {
		st := c.view.Get()
		if st.Snapshot == nil {
			return "0"
		}
		return fmt.Sprintf("%d", len(st.Snapshot.Items))
	}
	genreCount := func() string {
		st := c.view.Get()
		if st.Index == nil {
			return "0"
		}
		return fmt.Sprintf("%d", len(st.Index.Genres("")))
	}
	playlistCount := func() string {
		st := c.view.Get()
		if st.Snapshot == nil {
			return "0"
		}
		return fmt.Sprintf("%d", len(st.Snapshot.Playlists))
	}
	photoCount := func() string {
		st := c.view.Get()
		if st.Snapshot == nil {
			return "0"
		}
		return fmt.Sprintf("%d", len(st.Snapshot.Pictures))
	}
	videoCount := func() string {
		st := c.view.Get()
		if st.Snapshot == nil {
			return "0"
		}
		return fmt.Sprintf("%d", len(st.Snapshot.Videos))
	}

	ui.Column().Style(s.Of(
		s.Width(leftRailWidth),
		s.NoShrink(true),
		s.Height(s.Fill),
		s.Dynamic(func() s.Attr {
			if c.sidebarCollapsed.Get() {
				return s.X(-leftRailWidth)
			}
			return s.Attr{}
		}),
		s.Dynamic(func() s.Attr {
			if vibrant.Get() {
				return clearBg
			}
			return s.Background(s.Palette.Surface)
		}),
		ui.Animate(slideTr),
	)).Children(func() {
		// Drag region reserving room for macOS traffic lights
		ui.Row().Style(s.Of(
			s.Height(titleBarHeight),
			s.NoShrink(true),
			s.Width(s.Fill),
			s.Padding(0, 10, 0, 76),
			s.Align(s.Center),
		)).DragWindow().Children(func() {
			ui.Spacer()
			ui.Button("").Style(iconBtnStyle).Label("Hide sidebar").Tooltip("Hide sidebar (⌘⌃S)").
				OnClick(func() { c.sidebarCollapsed.Set(true) }).
				Children(func() {
					ui.Icon(iconSidebar).Style(s.Of(s.Width(15), s.Height(15)))
				})
		})

		// Native MyGo Sidebar with collapsible sections & badge counts
		ui.Sidebar(c.navPage, func() {
			ui.SidebarSection("Library", c.navSections[0], func() {
				ui.SidebarItem("artists", iconMusic, "Artists").Children(func() {
					ui.Badge(songCount)
				})
				ui.SidebarItem("genres", iconTag, "Genres").Children(func() {
					ui.Badge(genreCount)
				})
				ui.SidebarItem("playlists", iconList, "Playlists").Children(func() {
					ui.Badge(playlistCount)
				})
			})
			ui.SidebarSection("Media", c.navSections[1], func() {
				ui.SidebarItem("photos", iconImage, "Photos").Children(func() {
					ui.Badge(photoCount)
				})
				ui.SidebarItem("videos", iconVideo, "Videos").Children(func() {
					ui.Badge(videoCount)
				})
			})
		}).Label("Library").Style(s.Of(
			s.Grow(1),
			s.Background(s.Transparent),
			s.Padding(2, 10, 8, 10),
		))

		// Compact pinned device card + storage meter at bottom of sidebar
		ui.Column().Style(s.Of(
			s.Margin(4, 10, 10, 10),
			s.Padding(10, 11),
			s.Radius(10),
			s.Gap(6),
			s.Background(s.Palette.Text.Alpha(0.045)),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
		)).Children(func() {
			ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(7))).Children(func() {
				ui.Box().Style(s.Of(
					statusDot,
					s.Background(func() s.Color {
						st := c.view.Get()
						if st.Snapshot != nil && st.Snapshot.Identity.MTPZVerified {
							return s.Palette.Success
						}
						return s.Palette.Warning
					}),
				))
				ui.Text(func() string {
					st := c.view.Get()
					if st.Snapshot != nil && st.Snapshot.DeviceName != "" {
						return st.Snapshot.DeviceName
					}
					return "Zune 30"
				}).Style(s.Of(s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true), s.Grow(1)))
			})

			ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(5))).Children(func() {
				ui.Icon(iconShield).Style(s.Of(
					s.Width(11), s.Height(11),
					s.TextColor(func() s.Color {
						st := c.view.Get()
						if st.Snapshot != nil && st.Snapshot.Identity.MTPZVerified {
							return s.Palette.Accent
						}
						return s.Palette.Warning
					}),
				))
				ui.Text(func() string {
					st := c.view.Get()
					if st.Snapshot == nil {
						return ""
					}
					fw := st.Snapshot.Identity.FirmwareVersion
					if fw == "" {
						fw = "unknown fw"
					}
					if len(fw) > 5 {
						fw = fw[:5]
					}
					if st.Snapshot.Identity.MTPZVerified {
						return fmt.Sprintf("FW %s · MTPZ Verified", fw)
					}
					return fmt.Sprintf("FW %s · Unverified", fw)
				}).Style(s.Of(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.NoWrap(true)))
			})

			ui.Meter(func() float64 {
				st := c.view.Get()
				if st.Snapshot == nil || st.Snapshot.Storage.CapacityBytes == 0 {
					return 0
				}
				capBytes := st.Snapshot.Storage.CapacityBytes
				free := st.Snapshot.Storage.FreeBytes
				if free > capBytes {
					free = capBytes
				}
				return float64(capBytes-free) / float64(capBytes)
			}, 0, 1, &ui.MeterLevels{
				Warning:      0.80,
				Critical:     0.92,
				NormalColor:  s.LightDark(s.Hex("#0284C7"), s.Hex("#0EA5E9")),
				WarningColor: s.LightDark(s.Hex("#D97706"), s.Hex("#F59E0B")),
			}).Label("Device storage").Style(s.Of(s.Width(s.Fill), s.Height(5), s.Radius(999)))

			ui.Text(func() string {
				st := c.view.Get()
				if st.Snapshot == nil {
					return ""
				}
				return fmt.Sprintf("%s free of %s",
					planning.FormatBytes(st.Snapshot.Storage.FreeBytes),
					planning.FormatBytes(st.Snapshot.Storage.CapacityBytes))
			}).Style(s.Of(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.NoWrap(true)))
		})
	})
}

func buildUnifiedTitleBar(c *Controller, bar ui.Reader[ui.TitleBar]) {
	crumbPath := ui.NewMemoFunc(func() []string {
		st := c.view.Get()
		switch c.navPage.Get() {
		case "photos":
			return []string{"Photos"}
		case "videos":
			return []string{"Videos"}
		case "genres":
			g := c.genreSel.Get()
			if g == "" || g == allGenresKey {
				return []string{"Genres"}
			}
			return []string{"Genres", g}
		case "playlists":
			pid := c.playlistSel.Get()
			if pid == 0 || st.Index == nil {
				return []string{"Playlists"}
			}
			for _, pl := range st.Index.Playlists("") {
				if pl.ID == pid {
					return []string{"Playlists", pl.Name}
				}
			}
			return []string{"Playlists"}
		default:
			out := []string{"Artists"}
			if st.HasArtist {
				out = append(out, st.SelectedArtist)
			}
			if st.HasAlbum {
				out = append(out, st.SelectedAlbum.Name)
			}
			return out
		}
	}, nil)

	ui.Row().Style(s.Dynamic(func() s.Attr {
		leftPad := float32(14)
		ready := c.view.Get().Phase == store.PhaseReady
		if !ready || c.sidebarCollapsed.Get() {
			leftPad = bar.Get().Left + 14
		}
		rightPad := bar.Get().Right + 14
		return s.Of(titleBarBase, s.Padding(0, rightPad, 0, leftPad))
	})).DragWindow().Children(func() {
		// Show sidebar button when collapsed
		ui.Show(func() bool {
			return c.view.Get().Phase == store.PhaseReady && c.sidebarCollapsed.Get()
		}, func() {
			ui.Button("").Style(iconBtnStyle).Label("Show sidebar").Tooltip("Show sidebar (⌘⌃S)").
				OnClick(func() { c.sidebarCollapsed.Set(false) }).
				Children(func() {
					ui.Icon(iconSidebar).Style(s.Of(s.Width(15), s.Height(15)))
				})
		}, nil)

		// Title / clickable Breadcrumbs
		ui.Show(func() bool { return c.view.Get().Phase != store.PhaseReady }, func() {
			ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(7))).Children(func() {
				zuneEmblem(22)
				ui.Text("Gogozune").Style(s.Of(s.FontSize(14), s.FontWeight(s.Semibold)))
			})
		}, func() {
			ui.Breadcrumbs(crumbPath, func(i int) {
				if i == 0 {
					switch c.navPage.Peek() {
					case "artists":
						c.artistSel.Set("")
						c.albumKey.Set("")
					case "genres":
						c.genreSel.Set("")
					case "playlists":
						c.playlistSel.Set(0)
					}
				} else if i == 1 && c.navPage.Peek() == "artists" {
					c.albumKey.Set("")
				}
			}).Label("Location").Style(s.Of(s.FontSize(13.5), s.FontWeight(s.Semibold), s.MinWidth(0)))
		})

		ui.Spacer()

		ui.Show(func() bool { return c.view.Get().Phase == store.PhaseReady }, func() {
			// View switcher: List vs Grid (Artists view only)
			ui.Show(func() bool { return c.navPage.Get() == "artists" }, func() {
				styledSegmented(c.albumViewMode, "Album view", "List", "Grid").
					Style(s.Of(s.Width(100), s.NoShrink(true)))
			}, nil)

			// Safety mode pill
			modeBtn := ui.Button("").Label("Safety Mode").
				Disabled(func() bool { return c.view.Get().Activity != nil }).
				Style(s.Of(
					s.Height(28),
					s.Padding(0, 10),
					s.Radius(7),
					s.Gap(6),
					s.NoShrink(true),
					s.Align(s.Center),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
					s.Background(s.Palette.Background),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
				)).
				OnClick(func() { c.modeOpen.Set(!c.modeOpen.Peek()) }).
				Children(func() {
					ui.Box().Style(s.Of(
						statusDot,
						s.Background(func() s.Color {
							switch c.view.Get().SafetyMode {
							case model.SafetyReadOnly:
								return s.Palette.Accent
							case model.SafetyAddOnly:
								return s.Palette.Success
							default:
								return s.Palette.Warning
							}
						}),
					))
					ui.Text(func() string {
						return c.view.Get().SafetyMode.String()
					}).Style(s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.NoWrap(true)))
				})

			ui.Popover(modeBtn, c.modeOpen, func(panel ui.Element) {
				panel.Style(s.Of(s.Width(306), popoverPanelStyle))
				modeOption(c, model.SafetyReadOnly, "Browse, preview plans, export backups", iconLock, s.Palette.Accent)
				modeOption(c, model.SafetyAddOnly, "Add confirmed new audio tracks (skip duplicates)", iconShield, s.Palette.Success)
				modeOption(c, model.SafetyFullManage, "Edit metadata, albums, playlists, overwrite & delete", iconUnlock, s.Palette.Warning)
			})

			// Backup button (short label so it never truncates)
			ui.Button("").Label("Backup library").Tooltip("Backup library with SHA-256 manifest (⌘B)").
				Disabled(func() bool { return c.view.Get().Activity != nil }).
				Style(s.Of(s.Height(28), s.Padding(0, 10), s.Gap(5), s.Radius(7), s.NoShrink(true))).
				OnClick(func() { c.TriggerBackup() }).
				Children(func() {
					ui.Icon(iconDownload).Style(s.Of(s.Width(13), s.Height(13)))
					ui.Text("Backup").Style(s.Of(s.FontSize(12), s.NoWrap(true)))
				})

			// Context-aware primary CTA
			ui.PrimaryButton("").Label("Add media").Tooltip("Add files to current section (⌘O)").
				Disabled(func() bool {
					st := c.view.Get()
					if st.Activity != nil {
						return true
					}
					if c.mediaSection.Get() == 0 {
						return c.flow.Get().IsPreparing
					}
					return !(st.FullManageEnable && st.SafetyMode.CanAddMedia())
				}).
				Style(s.Of(s.Height(28), s.Padding(0, 11), s.Gap(5), s.Radius(7), s.NoShrink(true))).
				OnClick(func() { c.TriggerAdd() }).
				Children(func() {
					ui.Icon(iconPlus).Style(s.Of(s.Width(13), s.Height(13)))
					ui.Text(func() string {
						switch c.mediaSection.Get() {
						case 1:
							return "Add Photo…"
						case 2:
							return "Add Video…"
						default:
							if c.view.Get().SafetyMode == model.SafetyReadOnly {
								return "Preview…"
							}
							return "Add…"
						}
					}).Style(s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.NoWrap(true)))
				})

			// Compact search field
			c.searchEl = ui.SearchField(c.search).
				Placeholder("Search").
				Label("Search library").
				Style(s.Of(s.Width(156), s.NoShrink(true)))
		}, nil)
	})
}

func modeOption(c *Controller, mode model.SafetyMode, desc string, icon *ui.SVG, accent s.Color) {
	ui.Row().Style(s.Of(
		s.Width(s.Fill),
		s.Padding(8, 10),
		s.Radius(7),
		s.Gap(10),
		s.Align(s.Center),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Dynamic(func() s.Attr {
			if c.view.Get().SafetyMode == mode {
				return s.Background(s.Palette.Selection)
			}
			return s.Attr{}
		}),
	)).OnClick(func() {
		c.switchSafetyMode(mode)
	}).Children(func() {
		ui.Box().Style(s.Of(
			s.Width(28), s.Height(28), s.Radius(6),
			s.Background(accent.Alpha(0.14)),
			s.Align(s.Center), s.Justify(s.Center),
			s.NoShrink(true),
		)).Children(func() {
			ui.Icon(icon).Style(s.Of(s.Width(14), s.Height(14), s.TextColor(accent)))
		})
		ui.Column().Style(s.Of(s.Grow(1), s.Gap(1))).Children(func() {
			ui.Text(mode.String()).Style(s.Of(s.FontSize(12.5), s.FontWeight(s.Medium)))
			ui.Text(desc).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted)))
		})
		ui.Show(func() bool { return c.view.Get().SafetyMode == mode }, func() {
			ui.Icon(iconCheck).Style(s.Of(s.Width(13), s.Height(13), s.TextColor(accent)))
		}, nil)
	})
}

func buildFooter(c *Controller) {
	ui.Show(func() bool { return c.view.Get().Phase == store.PhaseReady }, func() {
		ui.Row().Style(footerStyle).Children(func() {
			ui.Text(func() string {
				st := c.view.Get()
				if st.Index == nil {
					return ""
				}
				switch c.navPage.Get() {
				case "photos":
					n := 0
					if st.Snapshot != nil {
						n = len(st.Snapshot.Pictures)
					}
					if n == 1 {
						return "1 photo"
					}
					return fmt.Sprintf("%d photos", n)
				case "videos":
					n := 0
					if st.Snapshot != nil {
						n = len(st.Snapshot.Videos)
					}
					if n == 1 {
						return "1 video"
					}
					return fmt.Sprintf("%d videos", n)
				case "genres":
					g := c.genreSel.Get()
					var n int
					if g == "" || g == allGenresKey {
						n = len(st.Index.ItemsByGenre(nil, st.SearchText))
					} else {
						n = len(st.Index.ItemsByGenre(&g, st.SearchText))
					}
					if n == 1 {
						return "1 song"
					}
					return fmt.Sprintf("%d songs", n)
				case "playlists":
					pid := c.playlistSel.Get()
					n := 0
					if pid > 0 {
						n = len(st.Index.PlaylistItems(pid, st.SearchText))
					}
					if n == 1 {
						return "1 song"
					}
					return fmt.Sprintf("%d songs", n)
				default:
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
					n := len(st.Index.Items(artist, album, st.SearchText))
					if n == 1 {
						return "1 song"
					}
					return fmt.Sprintf("%d songs", n)
				}
			}).Style(s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))).
				ContentTransition(ui.ContentTransition{Numeric: true, Animation: ui.Snappy})

			ui.Spacer()

			ui.Text(func() string {
				st := c.view.Get()
				if st.Snapshot == nil {
					return ""
				}
				return fmt.Sprintf("%s · %s", st.SafetyMode.String(),
					planning.FormatBytes(st.Snapshot.Storage.FreeBytes)+" free")
			}).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted)))
		})
	}, nil)
}

func buildActivityBar(c *Controller) {
	ui.Show(func() bool { return c.view.Get().Activity != nil }, func() {
		ui.Row().Style(s.Of(
			s.Width(s.Fill),
			s.Padding(9, 14),
			s.Gap(12),
			s.Align(s.Center),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1, 0, 0, 0),
			s.BorderColor(s.Palette.Border),
			ui.Animate(drawerTr),
			s.Enter(s.Opacity(0), s.Collapse(true)),
			s.Exit(s.Opacity(0), s.Collapse(true)),
		)).Children(func() {
			ui.Spinner().Style(s.Of(s.Width(14), s.Height(14)))
			ui.Text(func() string {
				act := c.view.Get().Activity
				if act == nil {
					return ""
				}
				if act.CancelRequested {
					return fmt.Sprintf("%s — stopping after current file…", act.Title)
				}
				return fmt.Sprintf("%s (%d of %d)", act.Title, act.FileIndex, act.FileCount)
			}).Style(s.Of(s.FontSize(12), s.FontWeight(s.Medium)))

			ui.ProgressBar(func() float64 {
				act := c.view.Get().Activity
				if act == nil {
					return 0
				}
				return act.Fraction
			}).Label("Operation progress").Style(s.Of(s.Grow(1), s.Height(6), s.Radius(999)))

			ui.Button("Cancel").
				Disabled(func() bool {
					act := c.view.Get().Activity
					return act == nil || act.CancelRequested
				}).
				OnClick(func() { c.Store.CancelAfterCurrentFile() })
		})
	}, nil)
}

func buildSummaryBar(c *Controller, ctx *ui.Context) {
	ui.Show(func() bool {
		return c.summaryVisible.Get() && c.view.Get().LastSummary != nil
	}, func() {
		sum := c.view.Peek().LastSummary
		if sum != nil {
			c.maybeAutoDismiss(ctx, sum, c.summaryVersion)
		}
		ui.Row().Style(s.Of(
			s.Width(s.Fill),
			s.Padding(8, 14),
			s.Gap(10),
			s.Align(s.Center),
			s.BorderWidth(1, 0, 0, 0),
			s.BorderColor(s.Palette.Border),
			ui.Animate(drawerTr),
			s.Enter(s.Opacity(0), s.Collapse(true)),
			s.Exit(s.Opacity(0), s.Collapse(true)),
			s.Dynamic(func() s.Attr {
				s2 := c.view.Get().LastSummary
				if s2 != nil && s2.NeedsAttention() {
					return s.Background(s.Palette.Warning.Alpha(0.11))
				}
				return s.Background(s.Palette.Success.Alpha(0.09))
			}),
		)).Children(func() {
			ui.Icon(func() *ui.SVG {
				s2 := c.view.Get().LastSummary
				if s2 != nil && s2.NeedsAttention() {
					return iconAlert
				}
				return iconCheck
			}).Style(s.Of(
				s.Width(14), s.Height(14),
				s.TextColor(func() s.Color {
					s2 := c.view.Get().LastSummary
					if s2 != nil && s2.NeedsAttention() {
						return s.Palette.Warning
					}
					return s.Palette.Success
				}),
			))

			ui.Text(func() string {
				s2 := c.view.Get().LastSummary
				if s2 == nil {
					return ""
				}
				return fmt.Sprintf("%s: %s", s2.Title, s2.Headline())
			}).Style(s.Of(s.FontSize(12), s.FontWeight(s.Medium)))

			ui.Spacer()

			detailsBtn := ui.Button("Details").Style(s.Height(24)).OnClick(func() {
				c.infoOpen.Set(!c.infoOpen.Peek())
			})
			ui.Popover(detailsBtn, c.infoOpen, func(panel ui.Element) {
				panel.Style(s.Of(s.Width(400), s.MaxHeight(300), popoverPanelStyle, s.Padding(14), s.Gap(8)))
				s2 := c.view.Peek().LastSummary
				if s2 == nil {
					return
				}
				ui.ScrollView().Children(func() {
					ui.Column().Style(s.Gap(8)).Children(func() {
						if len(s2.Uncertain) > 0 {
							ui.Text("Uncertain — reconnect & rescan before retrying:").
								Style(s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Warning)))
							for _, u := range s2.Uncertain {
								ui.Text(fmt.Sprintf("• %s — %s", u.Name, u.Reason)).Style(s.FontSize(11))
							}
						}
						if len(s2.Failed) > 0 {
							ui.Text("Failed:").
								Style(s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Danger)))
							for _, f := range s2.Failed {
								ui.Text(fmt.Sprintf("• %s — %s", f.Name, f.Reason)).Style(s.FontSize(11))
							}
						}
						if len(s2.Skipped) > 0 {
							ui.Text("Skipped:").Style(s.Of(s.FontSize(12), s.FontWeight(s.Semibold)))
							for _, sk := range s2.Skipped {
								ui.Text("• " + sk).Style(s.FontSize(11))
							}
						}
						if len(s2.NotDone) > 0 {
							ui.Text("Not done: " + strings.Join(s2.NotDone, ", ")).Style(s.FontSize(11))
						}
						if len(s2.Succeeded) > 0 {
							ui.Text(fmt.Sprintf("Succeeded: %d", len(s2.Succeeded))).
								Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted)))
						}
					})
				})
			})

			ui.Button("").Style(iconBtnStyle).Label("Dismiss").Tooltip("Dismiss").OnClick(func() {
				c.infoOpen.Set(false)
				c.summaryVisible.Set(false)
				c.Store.DismissSummary()
			}).Children(func() {
				ui.Icon(iconX).Style(s.Of(s.Width(13), s.Height(13)))
			})
		})
	}, nil)
}
