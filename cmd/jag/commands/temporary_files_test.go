// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/toitlang/jaguar/cmd/jag/directory"
)

// recordingToit stands in for the 'toit' executable of the SDK. It fails if the
// arguments contain $FAKE_FAILURE.
const recordingToit = `#!/bin/sh
output=
previous=
for argument in "$@"; do
  if [ "$argument" = "$FAKE_FAILURE" ]; then exit 1; fi
  if [ "$previous" = "-o" ]; then output="$argument"; fi
  previous="$argument"
done
case " $* " in
  *" version "*) echo "v2.0.0" ;;
  *" show "*) echo '{"chip": "esp32"}' ;;
  *" container list "*) echo '{}' > "$output" ;;
  *) if [ -n "$output" ]; then echo "content" > "$output"; fi ;;
esac
`

func TestTemporaryFilesAreRemoved(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}

	info := Info{Version: "v1.0.0", SDKVersion: "v2.0.0"}
	infoBytes, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}

	cache := t.TempDir()
	version := filepath.Join(cache, "jaguar", info.Version)
	for path, content := range map[string]string{
		filepath.Join(version, "sdk", "bin", "toit"):                   recordingToit,
		filepath.Join(version, "sdk", "JAGUAR"):                        string(infoBytes),
		filepath.Join(version, "assets", "jaguar.snapshot"):            "snapshot",
		filepath.Join(version, "envelopes", "firmware-esp32.envelope"): "envelope",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv(directory.UserConfigPathEnv, filepath.Join(cache, "config.yaml"))
	t.Setenv(directory.SnapshotCachePathEnv, cache)

	for _, failure := range []string{"", "create", "install", "set", "list", "extract"} {
		t.Run("failure:"+failure, func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			t.Setenv("FAKE_FAILURE", failure)

			cmd := FirmwareExtractCmd()
			cmd.SilenceErrors = true
			cmd.SetArgs([]string{
				"--wifi-ssid", "ssid",
				"--wifi-password", "password",
				"--output", filepath.Join(t.TempDir(), "output"),
				"esp32",
			})
			err := cmd.ExecuteContext(SetInfo(context.Background(), info))
			if (err != nil) != (failure != "") {
				t.Fatalf("unexpected result: %v", err)
			}

			entries, err := os.ReadDir(tmp)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				t.Errorf("temporary file '%s' wasn't removed", entry.Name())
			}
		})
	}
}
