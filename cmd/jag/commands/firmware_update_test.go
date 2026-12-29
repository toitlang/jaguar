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

// fakeToit stands in for the 'toit' executable of the SDK. Like the real one it
// refuses partition arguments when it extracts a firmware for an update.
const fakeToit = `#!/bin/sh
output=
previous=
for argument in "$@"; do
  if [ "$previous" = "-o" ]; then output="$argument"; fi
  previous="$argument"
done
case " $* " in
  *" version "*) echo "v2.0.0" ;;
  *" show "*) echo '{"chip": "'$FAKE_CHIP'"}' ;;
  *" container list "*) echo '{}' > "$output" ;;
  *" --partitions "*" --format=binary "*|*" --format=binary "*" --partitions "*)
    echo "partitions can only be used with the 'image' format" >&2
    exit 1 ;;
  *" extract "*) printf 'new firmware' > "$output" ;;
esac
`

func TestFirmwareUpdate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}

	for _, chip := range []string{"esp32", "esp32c3", "esp32c6", "esp32s2", "esp32s3"} {
		t.Run(chip, func(t *testing.T) {
			dir := t.TempDir()
			toit := filepath.Join(dir, "build", "host", "sdk", "bin", "toit")
			deviceConfig := filepath.Join(dir, "device.yaml")
			for path, content := range map[string]string{
				toit: fakeToit,
				filepath.Join(dir, "build", chip, "firmware.envelope"): "envelope",
				deviceConfig: "",
			} {
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0755); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("FAKE_CHIP", chip)
			t.Setenv("TMPDIR", dir)
			t.Setenv(directory.ToitRepoPathEnv, dir)
			t.Setenv(directory.UserConfigPathEnv, filepath.Join(dir, "config.yaml"))
			t.Setenv(directory.DeviceConfigPathEnv, deviceConfig)
			t.Setenv(directory.SnapshotCachePathEnv, dir)

			received := ""
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/identify":
					json.NewEncoder(w).Encode(map[string]interface{}{
						"method": "jaguar.identify",
						"payload": map[string]interface{}{
							"id":         "id",
							"name":       "device",
							"chip":       chip,
							"sdkVersion": "v2.0.0",
							"address":    "http://" + r.Host,
							"wordSize":   4,
						},
					})
				case "/firmware":
					body, _ := io.ReadAll(r.Body)
					received = string(body)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()

			cmd := FirmwareUpdateCmd()
			cmd.SetArgs([]string{
				"--device", strings.TrimPrefix(server.URL, "http://"),
				"--wifi-ssid", "ssid",
				"--wifi-password", "password",
				"--exclude-jaguar",
			})
			ctx := SetInfo(context.Background(), Info{Version: "v1.0.0", SDKVersion: "v2.0.0"})
			if err := cmd.ExecuteContext(ctx); err != nil {
				t.Fatal(err)
			}
			if received != "new firmware" {
				t.Fatalf("the device received %q", received)
			}
		})
	}
}
