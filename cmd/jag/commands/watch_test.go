// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

// fakeAnalyze stands in for 'toit analyze'. All files in the directory of the
// entrypoint are dependencies. Fails without dependencies if the entrypoint
// contains "no-dependencies", and with dependencies if it contains "error".
const fakeAnalyze = `#!/bin/sh
output="$3"
entrypoint="$6"
grep -q no-dependencies "$entrypoint" && exit 1
echo "$entrypoint:" > "$output"
for f in "$(dirname "$entrypoint")"/*.toit; do echo "  $f" >> "$output"; done
grep -q error "$entrypoint" && exit 1
exit 0
`

type watchTest struct {
	t          *testing.T
	dir        string
	entrypoint string
	runs       chan string
}

func startWatchTest(t *testing.T, content string) *watchTest {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}
	sdkDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(sdkDir, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdkDir, "bin", "toit"), []byte(fakeAnalyze), 0755); err != nil {
		t.Fatal(err)
	}

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &watchTest{t: t, dir: dir, entrypoint: filepath.Join(dir, "main.toit"), runs: make(chan string, 100)}
	w.write("main.toit", content)
	w.write("other.toit", "other")

	watcher, err := newWatcher()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := &cobra.Command{}
	cmd.SetContext(ctx)
	done, loop := onWatchChanges(cmd, watcher, &SDK{Path: sdkDir}, w.entrypoint, func(context.Context) error {
		data, err := os.ReadFile(w.entrypoint)
		w.runs <- string(data)
		return err
	})
	go loop()
	t.Cleanup(func() {
		cancel()
		<-done
		watcher.Close()
	})

	w.expectRun(content)
	// Give the watcher time to find the dependencies.
	time.Sleep(500 * time.Millisecond)
	return w
}

func (w *watchTest) write(name string, content string) {
	w.t.Helper()
	if err := os.WriteFile(filepath.Join(w.dir, name), []byte(content), 0644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *watchTest) expectRun(content string) {
	w.t.Helper()
	select {
	case actual := <-w.runs:
		if actual != content {
			w.t.Fatalf("expected a run with %q, got %q", content, actual)
		}
	case <-time.After(5 * time.Second):
		w.t.Fatalf("the program didn't run with %q", content)
	}
}

func (w *watchTest) expectNoRun() {
	w.t.Helper()
	select {
	case actual := <-w.runs:
		w.t.Fatalf("unexpected run with %q", actual)
	case <-time.After(500 * time.Millisecond):
	}
}

func TestWatchModifiedFiles(t *testing.T) {
	w := startWatchTest(t, "1")
	w.write("main.toit", "2")
	w.expectRun("2")
	w.expectNoRun()
	w.write("other.toit", "changed")
	w.expectRun("2")
	w.write("unrelated.txt", "changed")
	w.expectNoRun()
}

func TestWatchRenamedFile(t *testing.T) {
	w := startWatchTest(t, "1")
	// Many editors write a temporary file and rename it.
	w.write("main.toit.tmp", "2")
	if err := os.Rename(w.entrypoint+".tmp", w.entrypoint); err != nil {
		t.Fatal(err)
	}
	w.expectRun("2")
	w.expectNoRun()
}

func TestWatchWaitsForLastWrite(t *testing.T) {
	w := startWatchTest(t, "1")
	w.write("main.toit", "partial")
	time.Sleep(30 * time.Millisecond)
	w.write("main.toit", "complete")
	w.expectRun("complete")
	w.expectNoRun()
}

func TestWatchAfterInitialError(t *testing.T) {
	for _, content := range []string{"error", "no-dependencies"} {
		t.Run(content, func(t *testing.T) {
			w := startWatchTest(t, content)
			w.write("main.toit", "fixed")
			w.expectRun("fixed")
		})
	}
}
