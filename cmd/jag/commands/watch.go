// Copyright (C) 2021 Toitware ApS. All rights reserved.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/spf13/cobra"
)

func WatchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "watch <file>",
		Short: "Watch for changes to <file> and its dependencies and automatically re-run the code",
		Long: "Watch for changes to <file> and its dependencies and automatically re-run the code.\n" +
			"If you specify the device to be 'host' with the option '-d host', then the\n" +
			"program runs on the current computer instead.",
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			entrypoint := args[0]
			if stat, err := os.Stat(entrypoint); err != nil {
				if os.IsNotExist(err) {
					return fmt.Errorf("no such file or directory: '%s'", entrypoint)
				}
				return fmt.Errorf("can't stat file '%s', reason: %w", entrypoint, err)
			} else if stat.IsDir() {
				return fmt.Errorf("can't watch directory: '%s'", entrypoint)
			}

			ctx := cmd.Context()
			deviceSelect, err := parseDeviceFlag(cmd)
			if err != nil {
				return err
			}

			sdk, err := GetSDK(ctx)
			if err != nil {
				return err
			}

			optimizationLevel := -1
			if cmd.Flags().Changed("optimization-level") {
				optimizationLevel, err = cmd.Flags().GetInt("optimization-level")
				if err != nil {
					return err
				}
			}

			var run func(context.Context) error
			if name, ok := deviceSelect.(deviceNameSelect); ok && string(name) == "host" {
				run = func(runCtx context.Context) error {
					err := runOnHostWithSDK(runCtx, sdk, []string{entrypoint}, optimizationLevel, "")
					if runCtx.Err() != nil {
						return nil
					}
					return err
				}
			} else {
				programAssetsPath, err := GetProgramAssetsPath(cmd.Flags(), "assets")
				if err != nil {
					return err
				}

				device, err := GetDevice(ctx, sdk, true, deviceSelect)
				if err != nil {
					return err
				}
				run = func(context.Context) error {
					return RunFile(cmd, device, sdk, entrypoint, nil, programAssetsPath, optimizationLevel)
				}
			}

			watcher, err := newWatcher()
			if err != nil {
				return err
			}
			defer watcher.Close()

			waitCh, fn := onWatchChanges(cmd, watcher, sdk, entrypoint, run)
			go fn()

			<-waitCh
			return nil
		},
	}
	cmd.Flags().StringP("device", "d", "", "use device with a given name, id, or address")
	cmd.Flags().String("assets", "", "attach assets to the program")
	cmd.Flags().IntP("optimization-level", "O", 1, "optimization level")
	return cmd
}

type watcher struct {
	sync.Mutex
	watcher *fsnotify.Watcher

	dirs  map[string]struct{}
	paths map[string]struct{}
}

func newWatcher() (*watcher, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	return &watcher{
		watcher: w,
		paths:   map[string]struct{}{},
	}, nil
}

func (w *watcher) Close() error {
	return w.watcher.Close()
}

func (w *watcher) Events() chan fsnotify.Event {
	return w.watcher.Events
}

func (w *watcher) Errors() chan error {
	return w.watcher.Errors
}

func (w *watcher) Paths() []string {
	w.Mutex.Lock()
	defer w.Mutex.Unlock()

	var res []string
	for p := range w.paths {
		res = append(res, p)
	}
	return res
}

func (w *watcher) IsWatched(path string) bool {
	w.Mutex.Lock()
	defer w.Mutex.Unlock()

	_, ok := w.paths[path]
	return ok
}

func (w *watcher) Watch(paths ...string) (err error) {
	w.Mutex.Lock()
	defer w.Mutex.Unlock()

	for i, p := range paths {
		resolved, err := filepath.EvalSymlinks(p)
		if os.IsNotExist(err) {
			// Keep the path, in case the file is created again.
			continue
		}
		if err != nil {
			return err
		}
		paths[i] = resolved
	}

	candidateDirs := map[string]struct{}{}
	candidates := map[string]struct{}{}
	for _, p := range paths {
		dir := filepath.Dir(p)
		w.paths[p] = struct{}{}
		if _, ok := w.dirs[dir]; !ok {
			w.watcher.Add(dir)
		}
		candidateDirs[dir] = struct{}{}
		candidates[p] = struct{}{}
	}

	// Remove the files/watchers we don't need anymore.
	for p := range w.paths {
		if _, ok := candidates[p]; !ok {
			delete(w.paths, p)
		}
	}
	for d := range w.dirs {
		if _, ok := candidateDirs[d]; !ok {
			delete(w.dirs, d)
			w.watcher.Remove(d)
		}
	}
	return nil
}

func parseDependeniesToDirs(b []byte) []string {
	m := map[string]struct{}{}
	scanner := bufio.NewScanner(bytes.NewReader(b))
	for scanner.Scan() {
		p := strings.TrimSuffix(strings.TrimSpace(scanner.Text()), ":")
		if _, err := os.Stat(p); err == nil {
			m[p] = struct{}{}
		}
	}
	var res []string
	for r := range m {
		res = append(res, r)
	}
	return res
}

func onWatchChanges(
	cmd *cobra.Command,
	watcher *watcher,
	sdk *SDK,
	entrypoint string,
	run func(context.Context) error) (<-chan struct{}, func()) {
	doneCh := make(chan struct{})
	ctx := cmd.Context()

	updateWatcher := func(runCtx context.Context) {
		var paths []string
		if tmpFile, err := os.CreateTemp("", "*.txt"); err == nil {
			defer os.Remove(tmpFile.Name())
			tmpFile.Close()
			cmd := sdk.ToitAnalyze(runCtx, "--dependency-file", tmpFile.Name(), "--dependency-format", "plain", entrypoint)
			analyzeErr := cmd.Run()
			// The dependencies are also written if there are compilation errors.
			if b, err := os.ReadFile(tmpFile.Name()); err == nil {
				paths = parseDependeniesToDirs(b)
			}
			if analyzeErr != nil {
				// Because of the error, some dependencies might be missing. Also keep
				// watching the files we know of.
				paths = append(paths, watcher.Paths()...)
			}
		}

		if len(paths) == 0 {
			path, err := filepath.Abs(entrypoint)
			if err != nil {
				path = entrypoint
			}
			paths = []string{path}
		}

		if err := watcher.Watch(paths...); err != nil {
			fmt.Println("Failed to update watcher: ", err)
		}
	}

	runProgram := func(runCtx context.Context) {
		if err := run(runCtx); err != nil {
			fmt.Println("Error:", err)
		}
	}

	firstCtx, previousCancel := context.WithCancel(ctx)
	go updateWatcher(firstCtx)
	go runProgram(firstCtx)
	return doneCh, func() {
		defer close(doneCh)
		// Saving a file can lead to several events. Wait until there weren't any
		// events for a short time, so that we don't run a half-written program.
		const settleDuration = 100 * time.Millisecond
		var settled <-chan time.Time
		for {
			select {
			case event, ok := <-watcher.Events():
				if !ok {
					return
				}
				if !watcher.IsWatched(event.Name) {
					continue
				}
				// Many editors write to a temporary file, which they then rename. In
				// that case there is only a create event.
				if event.Op&(fsnotify.Write|fsnotify.Create) != 0 {
					if settled == nil {
						fmt.Printf("File modified '%s'\n", event.Name)
					}
					settled = time.After(settleDuration)
				}
			case <-settled:
				settled = nil
				previousCancel()
				var innerCtx context.Context
				innerCtx, previousCancel = context.WithCancel(ctx)
				go updateWatcher(innerCtx)
				go runProgram(innerCtx)
			case err, ok := <-watcher.Errors():
				if !ok {
					return
				}
				fmt.Println("Watch error:", err)
			case <-ctx.Done():
				return
			}
		}
	}
}
