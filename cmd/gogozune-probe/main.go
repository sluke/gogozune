// gogozune-probe inspects a real Zune 30 from the terminal using the same core
// packages as the desktop app. This CLI is strictly read-only until write
// commands are integrated with the confirmed Add-Only plan flow.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gogozune/internal/device"
	"gogozune/internal/library"
	"gogozune/internal/model"
	"gogozune/internal/mtp"
	"gogozune/internal/planning"
	"gogozune/internal/store"
	"gogozune/internal/testutil"
)

const usage = `usage: gogozune-probe <command>
Read-only commands:
  info                       device name, identity, firmware, MTPZ status, storage, counts
  list                       id, artist, album, title, format of every item
  albums                     id, artist, name, track count of every album object
  playlists                  id, name, track count, track ids of every native playlist
  genres                     genre name and track count across the library
  folders                    folder tree and default music/playlist/picture/video folder ids
  files                      all files reported by libmtp (id, parent, kind, format, size, name)
  exists <id>                yes / no
  get <id> <file>            copy an item to the Mac
  art-get <albumID> <file>   save an album object's cover ("no art" if none)
  read-check <dir>           verify exists, download, and album art reads
  backup <empty-dir>         export all items to an empty dir with verified SHA-256 manifest.json

Offline synthetic fixtures (no Zune needed):
  make-test-album <dir>      write three synthetic tagged MP3s
  make-unicode-check <dir>   write two MP3s comparing ID3 vs MTP-only Unicode titles

Write commands are disabled in this CLI release (even with --allow-write).
Use the desktop app's confirmed Add-Only plan flow to add audio tracks.

Set ZUNE_PROBE_PROGRESS=1 to print connect progress and stage timings.`

var errUsage = errors.New(usage)

type cliOptions struct {
	allowWrite bool
	cmd        string
	cmdArgs    []string
}

func isWriteCommand(cmd string) bool {
	switch cmd {
	case "put", "mkalbum", "mkplaylist", "upplaylist", "put-pic", "put-video", "art-put", "rm", "add-test-album":
		return true
	default:
		return false
	}
}

func parseArgs(args []string) (cliOptions, error) {
	var opts cliOptions
	var rest []string
	for _, a := range args {
		if a == "--allow-write" {
			opts.allowWrite = true
		} else {
			rest = append(rest, a)
		}
	}
	if len(rest) == 0 {
		return opts, errUsage
	}
	opts.cmd = rest[0]
	opts.cmdArgs = rest[1:]

	if isWriteCommand(opts.cmd) {
		return opts, fmt.Errorf("command %q is disabled: gogozune-probe is read-only until integrated with the confirmed Add-Only plan flow (even with --allow-write)", opts.cmd)
	}

	// Validate command and argument counts BEFORE connecting to any device.
	switch opts.cmd {
	case "make-test-album", "make-unicode-check", "exists", "read-check", "backup":
		if len(opts.cmdArgs) != 1 {
			return opts, errUsage
		}
	case "get", "art-get":
		if len(opts.cmdArgs) != 2 {
			return opts, errUsage
		}
	case "info", "list", "albums", "playlists", "genres", "folders", "files":
		if len(opts.cmdArgs) != 0 {
			return opts, errUsage
		}
	default:
		return opts, errUsage
	}

	// Validate numeric ID arguments up front so invalid IDs never open a USB session.
	switch opts.cmd {
	case "exists", "get", "art-get":
		if _, err := parseID(opts.cmdArgs[0]); err != nil {
			return opts, err
		}
	}
	return opts, nil
}

func parseID(s string) (uint32, error) {
	v, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("not an id: %s", s)
	}
	return uint32(v), nil
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, makeClient func() device.ReadOnlyClient) error {
	opts, err := parseArgs(args)
	if err != nil {
		return err
	}

	// Offline commands need no Zune connection.
	switch opts.cmd {
	case "make-test-album":
		dir := opts.cmdArgs[0]
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		art := testutil.JPEGBytes(300, 300)
		titles := []string{"Probe One", "Probe Two", "Tëst Ünicode / Song"}
		for i, title := range titles {
			p := filepath.Join(dir, fmt.Sprintf("%02d.mp3", i+1))
			err := testutil.WriteMP3(p, testutil.MP3Options{
				Title:       title,
				Artist:      "Gogozune Test",
				Album:       "Gogozune Test Album",
				AlbumArtist: "Gogozune Test",
				Track:       fmt.Sprintf("%d/3", i+1),
				Year:        "2026",
				Genre:       "Test",
				ArtworkJPEG: art,
				Seconds:     10,
			})
			if err != nil {
				return err
			}
			fmt.Fprintln(stdout, "wrote", p)
		}
		return nil

	case "make-unicode-check":
		dir := opts.cmdArgs[0]
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		art := testutil.JPEGBytes(300, 300)
		if err := testutil.WriteMP3(filepath.Join(dir, "01.mp3"), testutil.MP3Options{
			Title:       "Tëst ID3 Ünicode",
			Artist:      "Gogozune Test",
			Album:       "Gogozune Test Album 2",
			AlbumArtist: "Gogozune Test",
			Track:       "1",
			ArtworkJPEG: art,
			Seconds:     10,
			UseUTF16:    true,
		}); err != nil {
			return err
		}
		if err := testutil.WriteMP3(filepath.Join(dir, "Tëst MTP-only Ünicode.mp3"), testutil.MP3Options{
			Artist:      "Gogozune Test",
			Album:       "Gogozune Test Album 2",
			AlbumArtist: "Gogozune Test",
			Track:       "2",
			ArtworkJPEG: art,
			Seconds:     10,
		}); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "wrote", dir)
		return nil
	}

	reader := makeClient()
	started := time.Now()
	showProgress := os.Getenv("ZUNE_PROBE_PROGRESS") != ""
	var songsStart time.Time

	snap, err := reader.Connect(ctx, func(p model.ConnectProgress) {
		if p.Stage == model.StageReadingSongs && songsStart.IsZero() {
			songsStart = time.Now()
		}
		if showProgress {
			fmt.Fprintf(stderr, "[%5.1fs] %s %d/%d\n", time.Since(started).Seconds(), p.Stage, p.Done, p.Total)
		}
	})
	if err != nil {
		if !device.IsStuck(err) {
			_ = reader.Disconnect(ctx)
		}
		return fmt.Errorf("error: %w", err)
	}
	defer func() { _ = reader.Disconnect(ctx) }()

	if showProgress {
		total := time.Since(started).Seconds()
		objSec := total
		songSec := 0.0
		if !songsStart.IsZero() {
			objSec = songsStart.Sub(started).Seconds()
			songSec = time.Since(songsStart).Seconds()
		}
		fmt.Fprintf(stderr, "connect %.1fs (objects %.1fs, songs+albums %.1fs)\n", total, objSec, songSec)
	}

	switch opts.cmd {
	case "info":
		fmt.Fprintln(stdout, snap.DeviceName)
		fmt.Fprintf(stdout, "vid:pid: %04x:%04x\n", snap.Identity.VendorID, snap.Identity.ProductID)
		fmt.Fprintf(stdout, "model: %s %s\n", snap.Identity.Manufacturer, snap.Identity.Model)
		fmt.Fprintf(stdout, "firmware: %s\n", snap.Identity.FirmwareVersion)
		fmt.Fprintf(stdout, "mtpz data: %v, verified: %v\n", snap.Identity.MTPZDataPresent, snap.Identity.MTPZVerified)
		fmt.Fprintf(stdout, "library complete: %v\n", snap.LibraryComplete)
		for _, w := range snap.ReadWarnings {
			fmt.Fprintf(stdout, "warning: %s\n", w)
		}
		fmt.Fprintf(stdout, "storage: %s free of %s\n", planning.FormatBytes(snap.Storage.FreeBytes), planning.FormatBytes(snap.Storage.CapacityBytes))
		fmt.Fprintf(stdout, "items: %d\n", len(snap.Items))
		fmt.Fprintf(stdout, "albums: %d\n", len(snap.Albums))
		fmt.Fprintf(stdout, "playlists: %d\n", len(snap.Playlists))
		fmt.Fprintf(stdout, "pictures: %d\n", len(snap.Pictures))
		fmt.Fprintf(stdout, "videos: %d\n", len(snap.Videos))
		fmt.Fprintf(stdout, "folders: music=%d playlist=%d picture=%d video=%d\n",
			snap.Folders.Music, snap.Folders.Playlist, snap.Folders.Picture, snap.Folders.Video)
		idx := library.NewIndex(snap)
		fmt.Fprintf(stdout, "genres: %d\n", len(idx.Genres("")))

	case "list":
		for _, it := range snap.Items {
			fmt.Fprintln(stdout, strings.Join([]string{
				strconv.FormatUint(uint64(it.ID), 10),
				it.Artist, it.Album, it.Title, string(it.Format),
			}, "\t"))
		}

	case "albums":
		for _, a := range snap.Albums {
			fmt.Fprintln(stdout, strings.Join([]string{
				strconv.FormatUint(uint64(a.ID), 10),
				a.Artist, a.Name, strconv.Itoa(len(a.ItemIDs)),
			}, "\t"))
		}

	case "playlists":
		for _, pl := range snap.Playlists {
			idStrs := make([]string, len(pl.ItemIDs))
			for i, tid := range pl.ItemIDs {
				idStrs[i] = strconv.FormatUint(uint64(tid), 10)
			}
			fmt.Fprintln(stdout, strings.Join([]string{
				strconv.FormatUint(uint64(pl.ID), 10),
				pl.Name,
				strconv.Itoa(len(pl.ItemIDs)),
				strings.Join(idStrs, ","),
			}, "\t"))
		}

	case "genres":
		idx := library.NewIndex(snap)
		_, counts := idx.GenreCounts("")
		for _, gc := range counts {
			fmt.Fprintf(stdout, "%s\t%d\n", gc.Name, gc.Count)
		}

	case "folders":
		fmt.Fprintf(stdout, "defaults: music=%d playlist=%d picture=%d video=%d\n",
			snap.Folders.Music, snap.Folders.Playlist, snap.Folders.Picture, snap.Folders.Video)
		folders, err := reader.ListFolders(ctx)
		if err != nil {
			return fmt.Errorf("error: %w", err)
		}
		for _, f := range folders {
			fmt.Fprintf(stdout, "%d\tparent=%d\t%s\n", f.ID, f.ParentID, f.Name)
		}

	case "files":
		files, err := reader.ListAllFiles(ctx)
		if err != nil {
			return fmt.Errorf("error: %w", err)
		}
		for _, f := range files {
			fmt.Fprintf(stdout, "%d\tparent=%d\t%s\t%s\t%d\t%s\n", f.ID, f.ParentID, f.Kind, f.Format, f.FileSize, f.FileName)
		}

	case "exists":
		id, _ := parseID(opts.cmdArgs[0])
		ok, err := reader.ObjectExists(ctx, id)
		if err != nil {
			return fmt.Errorf("error: %w", err)
		}
		if ok {
			fmt.Fprintln(stdout, "yes")
		} else {
			fmt.Fprintln(stdout, "no")
		}

	case "get":
		id, _ := parseID(opts.cmdArgs[0])
		if err := reader.Download(ctx, id, opts.cmdArgs[1], nil); err != nil {
			return fmt.Errorf("error: %w", err)
		}
		fmt.Fprintln(stdout, "saved", opts.cmdArgs[1])

	case "art-get":
		id, _ := parseID(opts.cmdArgs[0])
		data, err := reader.AlbumArt(ctx, id)
		if err != nil {
			return fmt.Errorf("error: %w", err)
		}
		if len(data) == 0 {
			fmt.Fprintln(stdout, "no art")
			return nil
		}
		if err := os.WriteFile(opts.cmdArgs[1], data, 0o644); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "saved %s (%d bytes)\n", opts.cmdArgs[1], len(data))

	case "read-check":
		dir := opts.cmdArgs[0]
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		var mp3 *model.MediaItem
		for i := range snap.Items {
			if snap.Items[i].Format == model.FormatMP3 {
				cp := snap.Items[i]
				mp3 = &cp
				break
			}
		}
		if mp3 == nil {
			return errors.New("no MP3s found")
		}
		ok1, _ := reader.ObjectExists(ctx, mp3.ID)
		ok2, _ := reader.ObjectExists(ctx, 4_000_000_000)
		fmt.Fprintf(stdout, "exists %d: %v\n", mp3.ID, ok1)
		fmt.Fprintf(stdout, "exists 4000000000: %v\n", ok2)
		dest := filepath.Join(dir, "item.mp3")
		if err := reader.Download(ctx, mp3.ID, dest, nil); err != nil {
			return fmt.Errorf("error: %w", err)
		}
		info, err := os.Stat(dest)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "get %d '%s': %d bytes (expected %d)\n", mp3.ID, mp3.Title, info.Size(), mp3.FileSize)
		limit := 3
		if len(snap.Albums) < limit {
			limit = len(snap.Albums)
		}
		for _, a := range snap.Albums[:limit] {
			data, err := reader.AlbumArt(ctx, a.ID)
			if err != nil {
				fmt.Fprintf(stdout, "art %d '%s': error %v\n", a.ID, a.Name, err)
				continue
			}
			if len(data) == 0 {
				fmt.Fprintf(stdout, "art %d '%s': no art\n", a.ID, a.Name)
				continue
			}
			_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("art-%d.jpg", a.ID)), data, 0o644)
			fmt.Fprintf(stdout, "art %d '%s': %d bytes\n", a.ID, a.Name, len(data))
		}

	case "backup":
		if !snap.LibraryComplete {
			return errors.New("backup aborted: device library listing is incomplete")
		}
		dir := opts.cmdArgs[0]
		res := store.ExportItems(ctx, reader, snap.DeviceName, snap.Items, dir, store.ExportOptions{
			WriteManifest: true,
			FullBackup:    true,
		}, nil)
		for _, f := range res.Summary.Failed {
			fmt.Fprintf(stderr, "failed: %s — %s\n", f.Name, f.Reason)
		}
		for _, sk := range res.Summary.Skipped {
			fmt.Fprintf(stderr, "skipped: %s\n", sk)
		}
		if res.Incomplete || !res.ManifestWrote {
			return fmt.Errorf("backup incomplete: %s", res.Summary.Headline())
		}
		fmt.Fprintf(stdout, "wrote manifest.json (%d entries)\n", len(res.Entries))
	}

	return nil
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, func() device.ReadOnlyClient {
		return mtp.NewLiveDevice()
	}); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}
