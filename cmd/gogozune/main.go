package main

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gogozune/internal/device"
	"gogozune/internal/model"
	"gogozune/internal/mtp"
	"gogozune/internal/store"
	appUI "gogozune/internal/ui"
	"gogozune/internal/usb"
)

func main() {
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	zuneStore := store.New(func() device.ReadOnlyClient {
		return mtp.NewLiveDevice()
	})
	addFlow := store.NewAddFlow(zuneStore)
	ctrl := appUI.NewController(ctx, zuneStore, addFlow)

	var mainWin *mygo.Window
	var watcher *usb.Watcher
	var attachMu sync.Mutex
	var attachCancel context.CancelFunc
	var quittingMu sync.Mutex
	allowQuit := false
	isQuitting := false

	cancelPendingAttach := func() {
		attachMu.Lock()
		fn := attachCancel
		attachCancel = nil
		attachMu.Unlock()
		if fn != nil {
			fn()
		}
	}

	ctrl.PickAddPaths = func() []string {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   mainWin,
			Title:    "Select MP3 files",
			Multiple: true,
			Filters:  []mygo.FileFilter{{Name: "MP3 Audio", Extensions: []string{"mp3"}}},
		})
		if err != nil {
			return nil
		}
		return paths
	}
	ctrl.PickMediaPaths = func(kind model.MediaKind) []string {
		title := "Select photos"
		filter := mygo.FileFilter{Name: "Images", Extensions: []string{"jpg", "jpeg", "png"}}
		if kind == model.MediaKindVideo {
			title = "Select videos (320×240 WMV recommended)"
			filter = mygo.FileFilter{Name: "Videos", Extensions: []string{"wmv", "mp4", "m4v"}}
		}
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   mainWin,
			Title:    title,
			Multiple: true,
			Filters:  []mygo.FileFilter{filter},
		})
		if err != nil {
			return nil
		}
		return paths
	}
	ctrl.PickCoverImage = func() string {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  mainWin,
			Title:   "Select album cover image",
			Filters: []mygo.FileFilter{{Name: "Images", Extensions: []string{"jpg", "jpeg", "png"}}},
		})
		if err != nil || len(paths) == 0 {
			return ""
		}
		return paths[0]
	}
	ctrl.PickExportFolder = func() string {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:            mainWin,
			Title:             "Choose destination folder",
			Directory:         true,
			CreateDirectories: true,
		})
		if err != nil || len(paths) == 0 {
			return ""
		}
		return paths[0]
	}

	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		quittingMu.Lock()
		if allowQuit {
			quittingMu.Unlock()
			return
		}
		isQuitting = true
		quittingMu.Unlock()

		cancelPendingAttach()
		cancel()

		st := zuneStore.State()
		if st.Phase == store.PhaseStuck {
			quittingMu.Lock()
			allowQuit = true
			quittingMu.Unlock()
			return
		}
		if st.Activity == nil && st.Phase != store.PhaseConnecting {
			quittingMu.Lock()
			allowQuit = true
			quittingMu.Unlock()
			if watcher != nil {
				watcher.Stop()
			}
			quitCtx, qCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer qCancel()
			if err := zuneStore.PrepareToQuit(quitCtx); err != nil {
				log.Printf("quit warning: %v", err)
			}
			return
		}
		e.PreventDefault()

		go func() {
			if watcher != nil {
				watcher.Stop()
			}
			quitCtx, qCancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer qCancel()
			if err := zuneStore.PrepareToQuit(quitCtx); err != nil {
				log.Printf("quit warning: %v", err)
			}
			quittingMu.Lock()
			allowQuit = true
			quittingMu.Unlock()
			mygo.App.Quit()
		}()
	})

	mygo.App.WhenReady(func() {
		mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			{Role: mygo.RoleAppMenu},
			{
				Label: "File",
				Submenu: []*mygo.MenuItem{
					{Label: "Add Music…", Accelerator: "CmdOrCtrl+O", Click: func(_ *mygo.MenuItem, _ *mygo.Window) { ctrl.TriggerAdd() }},
					{Label: "Backup Library…", Accelerator: "CmdOrCtrl+B", Click: func(_ *mygo.MenuItem, _ *mygo.Window) { ctrl.TriggerBackup() }},
					{Type: mygo.MenuItemSeparator},
					{Role: mygo.RoleClose},
				},
			},
			{Role: mygo.RoleEditMenu},
			{
				Label: "View",
				Submenu: []*mygo.MenuItem{
					{Label: "Find…", Accelerator: "CmdOrCtrl+F", Click: func(_ *mygo.MenuItem, _ *mygo.Window) { ctrl.FocusSearch() }},
					{Type: mygo.MenuItemSeparator},
					{Label: "List View", Accelerator: "CmdOrCtrl+1", Click: func(_ *mygo.MenuItem, _ *mygo.Window) { ctrl.SetAlbumViewMode(0) }},
					{Label: "Album Grid", Accelerator: "CmdOrCtrl+2", Click: func(_ *mygo.MenuItem, _ *mygo.Window) { ctrl.SetAlbumViewMode(1) }},
					{Type: mygo.MenuItemSeparator},
					{Label: "Toggle Sidebar", Accelerator: "CmdOrCtrl+Ctrl+S", Click: func(_ *mygo.MenuItem, _ *mygo.Window) { ctrl.ToggleSidebar() }},
				},
			},
			{Role: mygo.RoleWindowMenu},
		}))

		mainWin = mygo.NewWindow(mygo.WindowOptions{
			Title:          "Gogozune",
			Width:          1060,
			Height:         680,
			MinWidth:       860,
			MinHeight:      500,
			StateKey:       "gogozune-main",
			TitleBarStyle:  mygo.TitleBarHiddenInset,
			TitleBarHeight: 52,
			Vibrancy:       mygo.VibrancySidebar,
			Content:        ui.View(appUI.RootView(ctrl)),
		})

		// Delay connect by 2s after attach so USB enumeration settles cleanly.
		// Pending delayed attaches are cancelled immediately on detach or quit.
		watcher = usb.Start(func() {
			quittingMu.Lock()
			q := isQuitting
			quittingMu.Unlock()
			if q {
				return
			}
			cancelPendingAttach()
			delayCtx, delayCancel := context.WithCancel(ctx)
			attachMu.Lock()
			attachCancel = delayCancel
			attachMu.Unlock()
			defer delayCancel()

			t := time.NewTimer(2 * time.Second)
			defer t.Stop()
			select {
			case <-delayCtx.Done():
				return
			case <-t.C:
			}
			quittingMu.Lock()
			q = isQuitting
			quittingMu.Unlock()
			if q || delayCtx.Err() != nil {
				return
			}
			zuneStore.DeviceAttached(delayCtx)
		}, func() {
			cancelPendingAttach()
			zuneStore.DeviceDetached()
		})
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
