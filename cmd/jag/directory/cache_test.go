// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package directory

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestOldCachePaths(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	for _, name := range []string{"v1.0.0", "v2.0.0", "sdk", "snapshots"} {
		if err := os.MkdirAll(filepath.Join(cache, "jaguar", name), 0755); err != nil {
			t.Fatal(err)
		}
	}

	paths, err := GetOldCachePaths("v2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{
		filepath.Join(cache, "jaguar", "sdk"),
		filepath.Join(cache, "jaguar", "v1.0.0"),
	}
	if !reflect.DeepEqual(paths, expected) {
		t.Fatalf("got %v, want %v", paths, expected)
	}
}

func TestInvalidXdgDirectoriesAreIgnored(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, value := range []string{"", ".", "relative"} {
		t.Setenv("XDG_CACHE_HOME", value)
		path, err := GetSDKCachePath("v1.0.0")
		if err != nil {
			t.Fatal(err)
		}
		if expected := filepath.Join(home, ".cache", "jaguar", "v1.0.0", "sdk"); path != expected {
			t.Fatalf("XDG_CACHE_HOME='%s': got %s, want %s", value, path, expected)
		}
	}
}
