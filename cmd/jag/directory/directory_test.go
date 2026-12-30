// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package directory

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func writeValue(value string) error {
	cfg, err := GetDeviceConfig()
	if err != nil {
		return err
	}
	cfg.Set("value", value)
	return WriteConfig(cfg)
}

func TestWriteConfigInParallel(t *testing.T) {
	// The directory doesn't exist yet.
	dir := filepath.Join(t.TempDir(), "sub")
	path := filepath.Join(dir, "device.yaml")
	t.Setenv(DeviceConfigPathEnv, path)
	value := strings.Repeat("x", 100_000)
	if err := writeValue(value); err != nil {
		t.Fatal(err)
	}

	if runtime.GOOS == "windows" {
		t.Skip("on Windows, files can't be replaced while they are read")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if err := writeValue(value); err != nil {
					t.Error(err)
					return
				}
				cfg, err := GetDeviceConfig()
				if err != nil {
					t.Error(err)
					return
				}
				if actual := cfg.GetString("value"); actual != value {
					t.Errorf("read a partial configuration with %d bytes", len(actual))
					return
				}
			}
		}()
	}
	wg.Wait()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("temporary files were left: %v", entries)
	}
}

func TestWriteConfigKeepsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.yaml")
	link := filepath.Join(dir, "device.yaml")
	if err := os.WriteFile(target, []byte("value: old\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skip("can't create symbolic links")
	}
	t.Setenv(DeviceConfigPathEnv, link)
	if err := writeValue("new"); err != nil {
		t.Fatal(err)
	}
	if stat, err := os.Lstat(link); err != nil || stat.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced")
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "value: new\n" {
		t.Errorf("unexpected content: %q", data)
	}
}
