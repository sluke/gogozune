package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"gogozune/internal/device"
	"gogozune/internal/model"
	"gogozune/internal/testutil/fakedevice"
)

func cliBaseSnapshot() model.DeviceSnapshot {
	return model.DeviceSnapshot{
		DeviceName: "CLI Zune",
		Identity: model.DeviceIdentity{
			VendorID:        model.ZuneVendorID,
			ProductID:       model.ZuneProductID,
			Manufacturer:    "Microsoft",
			Model:           "Zune",
			FirmwareVersion: "03.30.00039.00-00435",
			MTPZDataPresent: true,
			MTPZVerified:    true,
		},
		Items: []model.MediaItem{
			{ID: 1, Kind: model.MediaKindAudio, Title: "One", Artist: "Artist", Album: "Album", TrackNumber: 1, FileSize: 5, FileName: "01.mp3", Format: model.FormatMP3},
			{ID: 2, Kind: model.MediaKindAudio, Title: "Two", Artist: "Artist", Album: "Album", TrackNumber: 2, FileSize: 5, FileName: "02.mp3", Format: model.FormatMP3},
		},
		Storage:         model.StorageInfo{CapacityBytes: 30_000_000_000, FreeBytes: 20_000_000_000},
		LibraryComplete: true,
	}
}

func TestInvalidArgsAndWriteCommandsNeverConnect(t *testing.T) {
	cases := [][]string{
		{},
		{"unknown-cmd"},
		{"exists", "not-a-number"},
		{"info", "extra"},
		{"put", "song.mp3"},
		{"--allow-write", "put", "song.mp3"},
		{"--allow-write", "mkplaylist", "mix", "1"},
		{"--allow-write", "upplaylist", "1", "mix", "1"},
		{"--allow-write", "put-pic", "a.jpg"},
		{"--allow-write", "put-video", "a.wmv"},
		{"--allow-write", "rm", "1"},
		{"--allow-write", "add-test-album", "dir"},
	}

	for _, args := range cases {
		connects := 0
		var out, errBuf bytes.Buffer
		err := run(context.Background(), args, &out, &errBuf, func() device.ReadOnlyClient {
			connects++
			return fakedevice.NewFakeZuneDevice(cliBaseSnapshot())
		})
		if err == nil {
			t.Errorf("args %v: expected error, got nil", args)
		}
		if connects != 0 {
			t.Errorf("args %v: expected 0 device connections, got %d", args, connects)
		}
	}
}

func TestReadErrorDisconnectsOnce(t *testing.T) {
	fake := fakedevice.NewFakeZuneDevice(cliBaseSnapshot())
	fake.ConnectErr = device.NewError(device.KindLibMTP, "connect", "read failed")
	var out, errBuf bytes.Buffer
	err := run(context.Background(), []string{"info"}, &out, &errBuf, func() device.ReadOnlyClient {
		return fake
	})
	if err == nil {
		t.Fatalf("expected error from failed connect")
	}
	if fake.DisconnectCalls != 1 {
		t.Fatalf("expected DisconnectCalls=1 after failed connect, got %d", fake.DisconnectCalls)
	}
}

func TestBackupIncompleteReturnsErrorAndOmitsManifest(t *testing.T) {
	fake := fakedevice.NewFakeZuneDevice(cliBaseSnapshot())
	fake.DownloadHook = func(id uint32, destPath string, _ func(model.TransferProgress)) error {
		if id == 2 {
			return device.NewError(device.KindLibMTP, "download", "short read")
		}
		return os.WriteFile(destPath, []byte("hello"), 0o644)
	}
	dest := t.TempDir()
	var out, errBuf bytes.Buffer
	err := run(context.Background(), []string{"backup", dest}, &out, &errBuf, func() device.ReadOnlyClient {
		return fake
	})
	if err == nil {
		t.Fatalf("expected non-nil error for incomplete backup")
	}
	if _, statErr := os.Stat(filepath.Join(dest, "manifest.json")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("manifest.json must not exist after incomplete backup, err=%v", statErr)
	}
	if fake.DisconnectCalls != 1 {
		t.Fatalf("expected DisconnectCalls=1, got %d", fake.DisconnectCalls)
	}
}
