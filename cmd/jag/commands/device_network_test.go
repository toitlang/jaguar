// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// This test must also pass on a machine that isn't connected to a network.
func TestPingLocalDevice(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ping" || r.Header.Get(JaguarDeviceIDHeader) != "some-id" {
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer server.Close()

	device, err := NewDeviceNetworkFromJson(map[string]interface{}{
		"id":      "some-id",
		"address": server.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !device.Ping(context.Background(), &SDK{}) {
		t.Fatal("couldn't ping the device")
	}
}
