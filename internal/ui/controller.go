package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"gogozune/internal/model"
	"gogozune/internal/planning"
	"gogozune/internal/store"
)

// Controller bridges Store and AddFlow to MyGo UI signals.
// File-picker callbacks are injected so headless tests run without native panels.
type Controller struct {
	Store *store.Store
	Flow  *store.AddFlow

	PickAddPaths     func() []string
	PickMediaPaths   func(kind model.MediaKind) []string
	PickCoverImage   func() string
	PickExportFolder func() string

	// Reactive signals read by views
	view      *ui.Signal[store.ViewState]
	flow      *ui.Signal[store.FlowState]
	search    *ui.Signal[string]
	dropOver  *ui.Signal[bool]
	infoOpen  *ui.Signal[bool]
	modeOpen  *ui.Signal[bool]
	modeError *ui.Signal[string]

	// Layout & chrome state
	sidebarCollapsed *ui.Signal[bool]
	albumViewMode    *ui.Signal[int] // 0 = 3-column list, 1 = album grid
	searchEl         ui.Element
	toastFn          func(string)

	// Navigation & selection signals
	navPage      *ui.Signal[string] // "artists", "genres", "playlists", "photos", "videos"
	navSections  [2]*ui.Signal[bool]
	mediaSection *ui.Signal[int]    // 0 = Music, 1 = Photos, 2 = Videos
	railTab      *ui.Signal[int]    // 0 = Artists, 1 = Genres, 2 = Playlists
	artistSel    *ui.Signal[string] // "" = All Artists
	albumKey     *ui.Signal[string] // "" = All Albums
	genreSel     *ui.Signal[string] // "" = All Genres
	playlistSel  *ui.Signal[uint32] // 0 = no playlist selected
	songSel      *ui.Set[uint32]
	songSort     *ui.Signal[ui.SortOrder]
	genreSort    *ui.Signal[ui.SortOrder]
	videoSort    *ui.Signal[ui.SortOrder]

	// Media delete & thumbnail signals
	mediaDeleteOpen   *ui.Signal[bool]
	mediaDeleteTarget *ui.Signal[*model.MediaFile]
	cacheEpoch        uint64
	picMu             sync.Mutex
	picBitmaps        map[uint32]*ui.Bitmap
	picLoading        map[uint32]bool
	picBump           *ui.Signal[int]

	// Full Manage unlock & metadata/album editor dialog signals
	fullManageConfirmOpen *ui.Signal[bool]
	fullManageAck         *ui.Signal[bool]
	trackEditOpen         *ui.Signal[bool]
	trackEditIDs          []uint32
	trackEditIsBatch      bool
	trackEditTitle        *ui.Signal[string]
	trackEditArtist       *ui.Signal[string]
	trackEditAlbum        *ui.Signal[string]
	trackEditGenre        *ui.Signal[string]
	trackEditNumber       *ui.Signal[string]
	albumEditOpen         *ui.Signal[bool]
	albumEditID           uint32
	albumEditName         *ui.Signal[string]
	albumEditArtist       *ui.Signal[string]
	albumCreateOpen       *ui.Signal[bool]
	albumCreateIDs        []uint32
	albumCreateName       *ui.Signal[string]
	albumCreateArtist     *ui.Signal[string]

	// Playlist dialog signals
	plCreateOpen    *ui.Signal[bool]
	plCreateName    *ui.Signal[string]
	plRenameOpen    *ui.Signal[bool]
	plRenameID      uint32
	plRenameName    *ui.Signal[string]
	plAddTracksOpen *ui.Signal[bool]
	plAddTracksID   uint32
	plAddTracksSet  *ui.Set[uint32]
	plDeleteOpen    *ui.Signal[bool]
	plDeleteTarget  *ui.Signal[*model.PlaylistObject]

	// Dialog signals
	dupChoices     *ui.Signal[map[string]planning.DuplicateChoice]
	backupChecked  *ui.Signal[bool]
	pendingDelete  *ui.Signal[*planning.DeletePlan]
	deleteAlert    *ui.Signal[bool]
	summaryVisible *ui.Signal[bool]
	summaryVersion uint64
	lastSummaryPtr *store.OperationSummary

	// Album art bitmap cache
	artMu      sync.Mutex
	artBitmaps map[uint32]*ui.Bitmap
	artLoading map[uint32]bool
	artBump    *ui.Signal[int]

	// Split sizes
	artistWidth *ui.Signal[float32]
	albumWidth  *ui.Signal[float32]

	// Post callback marshals background updates onto the UI thread.
	postMu sync.Mutex
	postFn func(func())

	// Context for device actions
	ctx context.Context
}

// NewController creates a UI Controller wired to s and f.
func NewController(ctx context.Context, s *store.Store, f *store.AddFlow) *Controller {
	if ctx == nil {
		ctx = context.Background()
	}
	c := &Controller{
		Store:                 s,
		Flow:                  f,
		view:                  ui.NewSignalFunc(s.State(), func(a, b store.ViewState) bool { return a.Version == b.Version }),
		flow:                  ui.NewSignalFunc(f.State(), nil),
		search:                ui.NewSignal(""),
		dropOver:              ui.NewSignal(false),
		infoOpen:              ui.NewSignal(false),
		modeOpen:              ui.NewSignal(false),
		modeError:             ui.NewSignal(""),
		sidebarCollapsed:      ui.NewSignal(false),
		albumViewMode:         ui.NewSignal(0),
		navPage:               ui.NewSignal("artists"),
		navSections:           [2]*ui.Signal[bool]{ui.NewSignal(true), ui.NewSignal(true)},
		mediaSection:          ui.NewSignal(0),
		railTab:               ui.NewSignal(0),
		artistSel:             ui.NewSignal(""),
		albumKey:              ui.NewSignal(""),
		genreSel:              ui.NewSignal(""),
		playlistSel:           ui.NewSignal[uint32](0),
		songSel:               ui.NewSet[uint32](),
		songSort:              ui.NewSignal(ui.SortOrder{}),
		genreSort:             ui.NewSignal(ui.SortOrder{Column: "Artist"}),
		videoSort:             ui.NewSignal(ui.SortOrder{Column: "Name"}),
		mediaDeleteOpen:       ui.NewSignal(false),
		mediaDeleteTarget:     ui.NewSignal[*model.MediaFile](nil),
		picBitmaps:            make(map[uint32]*ui.Bitmap),
		picLoading:            make(map[uint32]bool),
		picBump:               ui.NewSignal(0),
		dupChoices:            ui.NewSignalFunc(map[string]planning.DuplicateChoice{}, nil),
		backupChecked:         ui.NewSignal(false),
		fullManageConfirmOpen: ui.NewSignal(false),
		fullManageAck:         ui.NewSignal(false),
		trackEditOpen:         ui.NewSignal(false),
		trackEditTitle:        ui.NewSignal(""),
		trackEditArtist:       ui.NewSignal(""),
		trackEditAlbum:        ui.NewSignal(""),
		trackEditGenre:        ui.NewSignal(""),
		trackEditNumber:       ui.NewSignal(""),
		albumEditOpen:         ui.NewSignal(false),
		albumEditName:         ui.NewSignal(""),
		albumEditArtist:       ui.NewSignal(""),
		albumCreateOpen:       ui.NewSignal(false),
		albumCreateName:       ui.NewSignal(""),
		albumCreateArtist:     ui.NewSignal(""),
		plCreateOpen:          ui.NewSignal(false),
		plCreateName:          ui.NewSignal(""),
		plRenameOpen:          ui.NewSignal(false),
		plRenameName:          ui.NewSignal(""),
		plAddTracksOpen:       ui.NewSignal(false),
		plAddTracksSet:        ui.NewSet[uint32](),
		plDeleteOpen:          ui.NewSignal(false),
		plDeleteTarget:        ui.NewSignal[*model.PlaylistObject](nil),
		pendingDelete:         ui.NewSignal[*planning.DeletePlan](nil),
		deleteAlert:           ui.NewSignal(false),
		summaryVisible:        ui.NewSignal(false),
		artBitmaps:            make(map[uint32]*ui.Bitmap),
		artLoading:            make(map[uint32]bool),
		artBump:               ui.NewSignal(0),
		artistWidth:           ui.NewSignal[float32](172),
		albumWidth:            ui.NewSignal[float32](228),
		ctx:                   ctx,
	}

	s.SetOnChange(func() {
		st := s.State()
		c.dispatch(func() {
			c.applyViewState(st)
		})
	})
	f.SetOnChange(func() {
		fs := f.State()
		c.dispatch(func() {
			if fs.Kind == store.FlowDuplicates {
				defaults := make(map[string]planning.DuplicateChoice, len(fs.Preparation.Duplicates))
				for _, d := range fs.Preparation.Duplicates {
					defaults[d.Incoming.Path] = planning.ChoiceSkip
				}
				c.dupChoices.Set(defaults)
			}
			if fs.Kind == store.FlowPlanPreview {
				c.backupChecked.Set(false)
			}
			c.flow.Set(fs)
		})
	})

	return c
}

// SetPost installs the UI thread dispatcher (Context.Post inside a mounted view).
func (c *Controller) SetPost(fn func(func())) {
	c.postMu.Lock()
	c.postFn = fn
	c.postMu.Unlock()
}

func (c *Controller) dispatch(fn func()) {
	c.postMu.Lock()
	post := c.postFn
	c.postMu.Unlock()
	if post != nil {
		post(fn)
		return
	}
	fn()
}

func (c *Controller) toast(msg string) {
	if c.toastFn != nil && msg != "" {
		c.toastFn(msg)
	}
}

// Exported actions for native macOS menu shortcuts.
func (c *Controller) TriggerAdd() {
	st := c.view.Peek()
	if st.Phase != store.PhaseReady || st.Activity != nil {
		return
	}
	switch c.mediaSection.Peek() {
	case 1:
		if st.FullManageEnable && st.SafetyMode.CanAddMedia() {
			c.triggerMediaPicker(model.MediaKindPicture)
		}
	case 2:
		if st.FullManageEnable && st.SafetyMode.CanAddMedia() {
			c.triggerMediaPicker(model.MediaKindVideo)
		}
	default:
		c.triggerAddPicker()
	}
}

func (c *Controller) TriggerBackup() {
	st := c.view.Peek()
	if st.Phase != store.PhaseReady || st.Activity != nil || st.Index == nil {
		return
	}
	items := st.Index.Items(nil, nil, "")
	ids := make([]uint32, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	c.triggerExportFull(model.SelectItems(ids...))
}

func (c *Controller) ToggleSidebar() {
	c.dispatch(func() {
		c.sidebarCollapsed.Set(!c.sidebarCollapsed.Peek())
	})
}

func (c *Controller) SetAlbumViewMode(mode int) {
	c.dispatch(func() {
		c.albumViewMode.Set(mode)
	})
}

func (c *Controller) FocusSearch() {
	c.dispatch(func() {
		c.searchEl.Focus()
	})
}

func (c *Controller) applyViewState(st store.ViewState) {
	c.view.Set(st)
	if st.Phase != store.PhaseReady {
		c.artMu.Lock()
		c.picMu.Lock()
		c.cacheEpoch++
		c.artBitmaps = make(map[uint32]*ui.Bitmap)
		c.artLoading = make(map[uint32]bool)
		c.picBitmaps = make(map[uint32]*ui.Bitmap)
		c.picLoading = make(map[uint32]bool)
		c.picMu.Unlock()
		c.artMu.Unlock()
		c.artistSel.Set("")
		c.albumKey.Set("")
		c.genreSel.Set("")
		c.playlistSel.Set(0)
		c.songSel.Clear()
	}
	if st.LastSummary == nil {
		c.summaryVisible.Set(false)
		c.lastSummaryPtr = nil
	} else if c.lastSummaryPtr != st.LastSummary {
		c.lastSummaryPtr = st.LastSummary
		c.summaryVersion++
		c.summaryVisible.Set(true)
	}
}

func (c *Controller) startAdd(paths []string) {
	if len(paths) == 0 {
		return
	}
	go c.Flow.Start(paths)
}

func (c *Controller) triggerAddPicker() {
	if c.PickAddPaths == nil {
		return
	}
	go func() {
		paths := c.PickAddPaths()
		if len(paths) > 0 {
			c.Flow.Start(paths)
		}
	}()
}

func (c *Controller) triggerExport(sel model.Selection, writeManifest bool) {
	if c.PickExportFolder == nil {
		return
	}
	go func() {
		folder := c.PickExportFolder()
		if folder == "" {
			return
		}
		c.Store.Export(c.ctx, sel, folder, store.ExportOptions{WriteManifest: writeManifest})
	}()
}

func (c *Controller) triggerExportFull(sel model.Selection) {
	if c.PickExportFolder == nil {
		return
	}
	go func() {
		folder := c.PickExportFolder()
		if folder == "" {
			return
		}
		c.Store.Export(c.ctx, sel, folder, store.ExportOptions{WriteManifest: true, FullBackup: true})
	}()
}

func (c *Controller) requestDelete(sel model.Selection) {
	plan, ok := c.Store.DeletePlan(sel)
	if !ok {
		return
	}
	cp := plan
	c.pendingDelete.Set(&cp)
	c.deleteAlert.Set(true)
}

func (c *Controller) confirmDelete() {
	plan := c.pendingDelete.Peek()
	c.pendingDelete.Set(nil)
	c.deleteAlert.Set(false)
	if plan == nil {
		return
	}
	p := *plan
	go c.Store.Delete(c.ctx, p)
}

func (c *Controller) switchSafetyMode(mode model.SafetyMode) {
	c.modeOpen.Set(false)
	if mode == model.SafetyFullManage && !c.view.Peek().FullManageEnable {
		c.fullManageAck.Set(false)
		c.fullManageConfirmOpen.Set(true)
		return
	}
	if err := c.Store.SetSafetyMode(mode); err != nil {
		c.modeError.Set(err.Error())
		return
	}
	c.toast("Mode: " + mode.String())
}

func (c *Controller) confirmUnlockFullManage() {
	c.fullManageConfirmOpen.Set(false)
	if !c.fullManageAck.Peek() {
		return
	}
	err := c.Store.UnlockFullManage(store.WriteConfirmation{
		TargetConfirmed:     true,
		Firmware33Confirmed: true,
		BackupConfirmed:     true,
		PowerConfirmed:      true,
	})
	if err != nil {
		c.modeError.Set(err.Error())
		return
	}
	c.toast("Mode: Full Manage")
}

func (c *Controller) openEditTracks(ids []uint32) {
	st := c.view.Peek()
	if len(ids) == 0 || st.Index == nil {
		return
	}
	c.trackEditIDs = append([]uint32(nil), ids...)
	c.trackEditIsBatch = len(ids) > 1
	if len(ids) == 1 {
		it, ok := st.Index.Item(ids[0])
		if !ok {
			return
		}
		c.trackEditTitle.Set(it.Title)
		c.trackEditArtist.Set(it.Artist)
		c.trackEditAlbum.Set(it.Album)
		c.trackEditGenre.Set(it.Genre)
		if it.TrackNumber > 0 {
			c.trackEditNumber.Set(fmt.Sprintf("%d", it.TrackNumber))
		} else {
			c.trackEditNumber.Set("")
		}
	} else {
		c.trackEditTitle.Set("")
		c.trackEditArtist.Set("")
		c.trackEditAlbum.Set("")
		c.trackEditGenre.Set("")
		c.trackEditNumber.Set("")
	}
	c.trackEditOpen.Set(true)
}

func (c *Controller) submitEditTracks() {
	ids := append([]uint32(nil), c.trackEditIDs...)
	isBatch := c.trackEditIsBatch
	var edit model.TrackMetadataEdit
	if !isBatch {
		title := c.trackEditTitle.Peek()
		artist := c.trackEditArtist.Peek()
		album := c.trackEditAlbum.Peek()
		genre := c.trackEditGenre.Peek()
		numStr := strings.TrimSpace(c.trackEditNumber.Peek())
		num := 0
		if numStr != "" {
			v, err := strconv.Atoi(numStr)
			if err != nil || v < 0 || v > 65535 {
				c.modeError.Set("Track number must be an integer between 0 and 65535.")
				return
			}
			num = v
		}
		edit = model.TrackMetadataEdit{
			Title:       &title,
			Artist:      &artist,
			Album:       &album,
			Genre:       &genre,
			TrackNumber: &num,
		}
	} else {
		// Batch mode: blank fields stay untouched so users can edit one shared tag safely.
		if v := strings.TrimSpace(c.trackEditArtist.Peek()); v != "" {
			edit.Artist = &v
		}
		if v := strings.TrimSpace(c.trackEditAlbum.Peek()); v != "" {
			edit.Album = &v
		}
		if v := strings.TrimSpace(c.trackEditGenre.Peek()); v != "" {
			edit.Genre = &v
		}
		if edit.IsEmpty() {
			c.trackEditOpen.Set(false)
			return
		}
	}
	c.trackEditOpen.Set(false)
	go func() {
		c.Store.UpdateTracksMetadata(c.ctx, ids, edit)
	}()
}

func (c *Controller) openEditAlbum(entry model.AlbumEntry) {
	if entry.AlbumObjectID == nil {
		c.openCreateAlbum(entry.ItemIDs)
		return
	}
	c.albumEditID = *entry.AlbumObjectID
	c.albumEditName.Set(entry.Key.Name)
	c.albumEditArtist.Set(entry.Key.AlbumArtist)
	c.albumEditOpen.Set(true)
}

func (c *Controller) submitEditAlbum() {
	id := c.albumEditID
	name := c.albumEditName.Peek()
	artist := c.albumEditArtist.Peek()
	c.albumEditOpen.Set(false)
	go func() {
		c.Store.UpdateAlbumDetails(c.ctx, id, name, artist)
	}()
}

func (c *Controller) triggerSetAlbumArt(albumID uint32) {
	if c.PickCoverImage == nil {
		return
	}
	go func() {
		path := c.PickCoverImage()
		if path == "" {
			return
		}
		if c.Store.SetAlbumArtFromFile(c.ctx, albumID, path) {
			c.artMu.Lock()
			delete(c.artBitmaps, albumID)
			delete(c.artLoading, albumID)
			c.artMu.Unlock()
			c.dispatch(func() {
				c.artBump.Update(func(n int) int { return n + 1 })
			})
		}
	}()
}

func (c *Controller) openCreateAlbum(ids []uint32) {
	if len(ids) == 0 {
		return
	}
	c.albumCreateIDs = append([]uint32(nil), ids...)
	name, artist := "", ""
	if st := c.view.Peek(); st.Index != nil {
		if it, ok := st.Index.Item(ids[0]); ok {
			name = it.Album
			artist = it.Artist
		}
	}
	c.albumCreateName.Set(name)
	c.albumCreateArtist.Set(artist)
	c.albumCreateOpen.Set(true)
}

func (c *Controller) submitCreateAlbum() {
	ids := append([]uint32(nil), c.albumCreateIDs...)
	name := c.albumCreateName.Peek()
	artist := c.albumCreateArtist.Peek()
	c.albumCreateOpen.Set(false)
	go func() {
		c.Store.CreateAlbumFromItems(c.ctx, name, artist, ids)
	}()
}

func (c *Controller) loadAlbumArt(albumID uint32) *ui.Bitmap {
	c.artMu.Lock()
	epoch := c.cacheEpoch
	if bm, ok := c.artBitmaps[albumID]; ok {
		c.artMu.Unlock()
		return bm
	}
	if c.artLoading[albumID] {
		c.artMu.Unlock()
		return nil
	}
	c.artLoading[albumID] = true
	c.artMu.Unlock()

	go func() {
		data := c.Store.AlbumArt(c.ctx, albumID)
		var bm *ui.Bitmap
		if len(data) > 0 {
			bm, _ = ui.DecodeBitmapScaled(data, 240)
		}
		c.artMu.Lock()
		stale := epoch != c.cacheEpoch
		if !stale {
			c.artBitmaps[albumID] = bm
			delete(c.artLoading, albumID)
		}
		c.artMu.Unlock()
		if stale {
			return
		}
		c.dispatch(func() {
			c.artBump.Update(func(n int) int { return n + 1 })
		})
	}()
	return nil
}

func (c *Controller) currentPlaylist(id uint32) (model.PlaylistObject, bool) {
	st := c.view.Peek()
	if st.Index == nil || id == 0 {
		return model.PlaylistObject{}, false
	}
	for _, p := range st.Index.Playlists("") {
		if p.ID == id {
			return p, true
		}
	}
	return model.PlaylistObject{}, false
}

func (c *Controller) openCreatePlaylist() {
	c.plCreateName.Set("")
	c.plCreateOpen.Set(true)
}

func (c *Controller) setNavPage(page string) {
	switch page {
	case "artists":
		c.mediaSection.Set(0)
		c.railTab.Set(0)
	case "genres":
		c.mediaSection.Set(0)
		c.railTab.Set(1)
	case "playlists":
		c.mediaSection.Set(0)
		c.railTab.Set(2)
	case "photos":
		c.mediaSection.Set(1)
	case "videos":
		c.mediaSection.Set(2)
	}
}

func (c *Controller) submitCreatePlaylist() {
	name := c.plCreateName.Peek()
	c.plCreateOpen.Set(false)
	go func() {
		if pl, ok := c.Store.CreatePlaylist(c.ctx, name, nil); ok {
			c.dispatch(func() {
				c.navPage.Set("playlists")
				c.setNavPage("playlists")
				c.playlistSel.Set(pl.ID)
			})
		}
	}()
}

func (c *Controller) openRenamePlaylist(pl model.PlaylistObject) {
	c.plRenameID = pl.ID
	c.plRenameName.Set(pl.Name)
	c.plRenameOpen.Set(true)
}

func (c *Controller) submitRenamePlaylist() {
	id := c.plRenameID
	name := c.plRenameName.Peek()
	c.plRenameOpen.Set(false)
	pl, ok := c.currentPlaylist(id)
	if !ok {
		return
	}
	pl.Name = name
	go func() {
		if updated, ok := c.Store.UpdatePlaylist(c.ctx, pl); ok {
			c.dispatch(func() { c.playlistSel.Set(updated.ID) })
		}
	}()
}

func (c *Controller) openAddTracksToPlaylist(pl model.PlaylistObject) {
	c.plAddTracksID = pl.ID
	c.plAddTracksSet.Clear()
	c.plAddTracksOpen.Set(true)
}

func (c *Controller) submitAddTracksToPlaylist() {
	id := c.plAddTracksID
	picked := c.plAddTracksSet.PeekKeys()
	c.plAddTracksOpen.Set(false)
	c.plAddTracksSet.Clear()
	if len(picked) == 0 {
		return
	}
	pl, ok := c.currentPlaylist(id)
	if !ok {
		return
	}
	pl.ItemIDs = append(append([]uint32(nil), pl.ItemIDs...), picked...)
	go func() {
		if updated, ok := c.Store.UpdatePlaylist(c.ctx, pl); ok {
			c.dispatch(func() { c.playlistSel.Set(updated.ID) })
		}
	}()
}

func (c *Controller) addSongToPlaylist(playlistID, songID uint32) {
	pl, ok := c.currentPlaylist(playlistID)
	if !ok {
		return
	}
	pl.ItemIDs = append(append([]uint32(nil), pl.ItemIDs...), songID)
	go func() {
		if updated, ok := c.Store.UpdatePlaylist(c.ctx, pl); ok {
			c.dispatch(func() {
				if c.playlistSel.Peek() == playlistID {
					c.playlistSel.Set(updated.ID)
				}
			})
		}
	}()
}

func (c *Controller) movePlaylistTrack(playlistID uint32, from, delta int) {
	pl, ok := c.currentPlaylist(playlistID)
	if !ok {
		return
	}
	to := from + delta
	if from < 0 || to < 0 || from >= len(pl.ItemIDs) || to >= len(pl.ItemIDs) {
		return
	}
	ids := append([]uint32(nil), pl.ItemIDs...)
	ids[from], ids[to] = ids[to], ids[from]
	pl.ItemIDs = ids
	go func() {
		if updated, ok := c.Store.UpdatePlaylist(c.ctx, pl); ok {
			c.dispatch(func() { c.playlistSel.Set(updated.ID) })
		}
	}()
}

func (c *Controller) removePlaylistTrack(playlistID uint32, index int) {
	pl, ok := c.currentPlaylist(playlistID)
	if !ok || index < 0 || index >= len(pl.ItemIDs) {
		return
	}
	ids := append([]uint32(nil), pl.ItemIDs...)
	ids = append(ids[:index], ids[index+1:]...)
	pl.ItemIDs = ids
	go func() {
		if updated, ok := c.Store.UpdatePlaylist(c.ctx, pl); ok {
			c.dispatch(func() { c.playlistSel.Set(updated.ID) })
		}
	}()
}

func (c *Controller) requestDeletePlaylist(pl model.PlaylistObject) {
	cp := pl
	c.plDeleteTarget.Set(&cp)
	c.plDeleteOpen.Set(true)
}

func (c *Controller) confirmDeletePlaylist() {
	target := c.plDeleteTarget.Peek()
	c.plDeleteTarget.Set(nil)
	c.plDeleteOpen.Set(false)
	if target == nil {
		return
	}
	id := target.ID
	go func() {
		if c.Store.DeletePlaylist(c.ctx, id) {
			c.dispatch(func() {
				if c.playlistSel.Peek() == id {
					c.playlistSel.Set(0)
				}
			})
		}
	}()
}

func (c *Controller) triggerMediaPicker(kind model.MediaKind) {
	if c.PickMediaPaths == nil {
		return
	}
	go func() {
		paths := c.PickMediaPaths(kind)
		if len(paths) == 0 {
			return
		}
		if kind == model.MediaKindPicture {
			c.Store.AddPictures(c.ctx, paths)
		} else {
			c.Store.AddVideos(c.ctx, paths)
		}
	}()
}

func (c *Controller) triggerMediaExport(mf model.MediaFile) {
	if c.PickExportFolder == nil {
		return
	}
	go func() {
		folder := c.PickExportFolder()
		if folder == "" {
			return
		}
		c.Store.ExportMediaFile(c.ctx, mf, folder)
	}()
}

func (c *Controller) requestDeleteMedia(mf model.MediaFile) {
	cp := mf
	c.mediaDeleteTarget.Set(&cp)
	c.mediaDeleteOpen.Set(true)
}

func (c *Controller) confirmDeleteMedia() {
	target := c.mediaDeleteTarget.Peek()
	c.mediaDeleteTarget.Set(nil)
	c.mediaDeleteOpen.Set(false)
	if target == nil {
		return
	}
	mf := *target
	go c.Store.DeleteMediaFile(c.ctx, mf)
}

func (c *Controller) loadPictureThumb(id uint32) *ui.Bitmap {
	c.picMu.Lock()
	epoch := c.cacheEpoch
	if bm, ok := c.picBitmaps[id]; ok {
		c.picMu.Unlock()
		return bm
	}
	if c.picLoading[id] {
		c.picMu.Unlock()
		return nil
	}
	c.picLoading[id] = true
	c.picMu.Unlock()

	go func() {
		data := c.Store.ReadPictureBytes(c.ctx, id)
		var bm *ui.Bitmap
		if len(data) > 0 {
			bm, _ = ui.DecodeBitmapScaled(data, 320)
		}
		c.picMu.Lock()
		stale := epoch != c.cacheEpoch
		if !stale {
			c.picBitmaps[id] = bm
			delete(c.picLoading, id)
		}
		c.picMu.Unlock()
		if stale {
			return
		}
		c.dispatch(func() {
			c.picBump.Update(func(n int) int { return n + 1 })
		})
	}()
	return nil
}

func (c *Controller) maybeAutoDismiss(ctx *ui.Context, sum *store.OperationSummary, ver uint64) {
	if sum == nil || sum.NeedsAttention() {
		return
	}
	ctx.After(6*time.Second, func() {
		if c.summaryVersion == ver {
			c.summaryVisible.Set(false)
		}
	})
}
