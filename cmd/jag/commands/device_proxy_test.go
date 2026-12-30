// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"net/http"
	"os"
	"os/exec"
	"testing"
)

// TestDeviceProxy runs itself in a new process, because Go reads the proxy
// variables only once.
func TestDeviceProxy(t *testing.T) {
	if os.Getenv("HTTP_PROXY") != "http://proxy.example:3128" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestDeviceProxy$")
		cmd.Env = append(os.Environ(), "HTTP_PROXY=http://proxy.example:3128", "NO_PROXY=")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, output)
		}
		return
	}

	proxy := deviceClient.Transport.(*http.Transport).Proxy
	for address, usesProxy := range map[string]bool{
		"http://192.168.1.7:9000": false,
		"http://10.0.0.7:9000":    false,
		"http://169.254.3.4:9000": false,
		"http://localhost:9000":   false,
		"http://8.8.8.8:9000":     true,
	} {
		request, err := http.NewRequest("GET", address+"/identify", nil)
		if err != nil {
			t.Fatal(err)
		}
		url, err := proxy(request)
		if err != nil {
			t.Fatal(err)
		}
		if (url != nil) != usesProxy {
			t.Errorf("proxy for %s: got %v", address, url)
		}
	}
}
