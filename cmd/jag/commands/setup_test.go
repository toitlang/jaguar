// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupSdkKeepsExistingFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "important")
	if err := os.WriteFile(path, []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}

	cmd := SetupSdkCmd(Info{Version: "v0.0.0", SDKVersion: "v0.0.0"})
	cmd.SetArgs([]string{dir})
	err := cmd.ExecuteContext(context.Background())
	if err == nil || !strings.Contains(err.Error(), "is not empty") {
		t.Fatalf("got %v for a directory that isn't empty", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestCheckEmptyDirectory(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{dir, filepath.Join(dir, "new")} {
		if err := checkEmptyDirectory(path); err != nil {
			t.Fatal(err)
		}
	}
}
