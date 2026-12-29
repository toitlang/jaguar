// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/toitlang/jaguar/cmd/jag/directory"
)

// updateToit stands in for the 'toit' executable of the SDK. It writes something into
// each requested output file.
const updateToit = `#!/bin/sh
previous=
for argument in "$@"; do
  if [ "$previous" = "-o" ]; then echo '{}' > "$argument"; fi
  previous="$argument"
done
case " $* " in
  *" version "*) echo "v2.0.0" ;;
  *" show "*) echo '{"chip": "esp32"}' ;;
esac
`

// TestFirmwareUpdateDefaultDevice tests that the update of a device only changes the
// entry of the default device if it is the updated one.
func TestFirmwareUpdateDefaultDevice(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}

	startDevice := func(id string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/identify":
				json.NewEncoder(w).Encode(map[string]interface{}{
					"method": "jaguar.identify",
					"payload": map[string]interface{}{
						"id":         id,
						"name":       "name-of-" + id,
						"chip":       "esp32",
						"sdkVersion": "v2.0.0",
						"address":    "http://" + r.Host,
						"wordSize":   4,
					},
				})
			case "/ping", "/firmware":
				io.Copy(io.Discard, r.Body)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
	}
	device := startDevice("default")
	defer device.Close()
	other := startDevice("other")
	defer other.Close()

	for _, test := range []struct {
		name    string
		args    []string
		updated bool
	}{
		{"default", nil, true},
		{"default by address", []string{"--device", strings.TrimPrefix(device.URL, "http://")}, true},
		{"other", []string{"--device", strings.TrimPrefix(other.URL, "http://")}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			toit := filepath.Join(dir, "build", "host", "sdk", "bin", "toit")
			envelope := filepath.Join(dir, "build", "esp32", "firmware.envelope")
			for path, content := range map[string]string{toit: updateToit, envelope: "envelope"} {
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0755); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("TMPDIR", dir)
			t.Setenv(directory.ToitRepoPathEnv, dir)
			t.Setenv(directory.UserConfigPathEnv, filepath.Join(dir, "config.yaml"))
			t.Setenv(directory.DeviceConfigPathEnv, filepath.Join(dir, "device.yaml"))
			t.Setenv(directory.SnapshotCachePathEnv, dir)

			cfg, err := directory.GetDeviceConfig()
			if err != nil {
				t.Fatal(err)
			}
			cfg.Set("device", map[string]interface{}{
				"id":         "default",
				"name":       "name-of-default",
				"chip":       "esp32",
				"sdkVersion": "v2.0.0",
				"address":    device.URL,
				"wordSize":   4,
			})
			if err := cfg.WriteConfig(); err != nil {
				t.Fatal(err)
			}

			cmd := FirmwareUpdateCmd()
			cmd.SetArgs(append([]string{
				"--wifi-ssid", "ssid",
				"--wifi-password", "password",
				"--exclude-jaguar",
			}, test.args...))
			ctx := SetInfo(context.Background(), Info{Version: "v1.0.0", SDKVersion: "v2.0.0"})
			if err := cmd.ExecuteContext(ctx); err != nil {
				t.Fatal(err)
			}

			cfg, err = directory.GetDeviceConfig()
			if err != nil {
				t.Fatal(err)
			}
			if name := cfg.GetString("device.name"); name != "name-of-default" {
				t.Errorf("the default device is now %q", name)
			}
			// The device gets a new ID with each update.
			if updated := cfg.GetString("device.id") != "default"; updated != test.updated {
				t.Errorf("updated the ID of the default device: %v", updated)
			}
		})
	}
}
