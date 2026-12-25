// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUninstallWarnsAboutUnknownContainer(t *testing.T) {
	tests := []struct {
		name       string
		container  string
		listStatus int
		warning    bool
	}{
		{"installed", "app", http.StatusOK, false},
		{"unknown", "nope", http.StatusOK, true},
		{"list fails", "nope", http.StatusInternalServerError, false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			uninstalled := ""
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/list":
					w.WriteHeader(test.listStatus)
					w.Write([]byte(`{"id-1": "jaguar", "id-2": "app"}`))
				case "/uninstall":
					uninstalled = r.Header.Get(JaguarContainerNameHeader)
				}
			}))
			defer server.Close()

			device, err := NewDeviceNetworkFromJson(map[string]interface{}{
				"name":    "test-device",
				"address": server.URL,
			})
			if err != nil {
				t.Fatal(err)
			}

			var warnings bytes.Buffer
			err = uninstallContainer(context.Background(), &SDK{}, device, test.container, &warnings)
			if err != nil {
				t.Fatal(err)
			}
			// Always sent, as the list could be outdated.
			if uninstalled != test.container {
				t.Errorf("uninstalled %q, want %q", uninstalled, test.container)
			}
			if got := strings.Contains(warnings.String(), "no container"); got != test.warning {
				t.Errorf("warning %v, want %v: %q", got, test.warning, warnings.String())
			}
		})
	}
}
