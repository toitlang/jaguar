// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"testing"
)

func headersOf(t *testing.T, define string) (map[string]string, error) {
	t.Helper()
	cmd := RunCmd()
	if err := cmd.ParseFlags([]string{"-D", define}); err != nil {
		t.Fatal(err)
	}
	defines, err := parseDefineFlags(cmd, "define")
	if err != nil {
		t.Fatal(err)
	}
	headers, _, err := splitDefines(defines)
	return headers, err
}

func TestTimeoutDefine(t *testing.T) {
	for define, expected := range map[string]string{
		"jag.timeout=10":   "10",
		"jag.timeout=1.5":  "2",
		"jag.timeout=10s":  "10",
		"jag.timeout=5m":   "300",
		"jag.timeout=1.5s": "2",
	} {
		headers, err := headersOf(t, define)
		if err != nil {
			t.Errorf("%s: %v", define, err)
		} else if actual := headers[JaguarContainerTimeoutHeader]; actual != expected {
			t.Errorf("%s: expected %q, got %q", define, expected, actual)
		}
	}
	if _, err := headersOf(t, "jag.timeout=true"); err == nil {
		t.Error("expected an error for a boolean timeout")
	}
}

func TestIntervalDefine(t *testing.T) {
	for define, expected := range map[string]string{
		"jag.interval=30s":   "30s",
		"jag.interval=1.5h":  "1h30m0s",
		"jag.interval=0.5m":  "30s",
		"jag.interval=1.5s":  "1.5s",
		"jag.interval=500µs": "500us",
	} {
		headers, err := headersOf(t, define)
		if err != nil {
			t.Errorf("%s: %v", define, err)
		} else if actual := headers[JaguarContainerIntervalHeader]; actual != expected {
			t.Errorf("%s: expected %q, got %q", define, expected, actual)
		}
	}
	for _, define := range []string{"jag.interval=-5s", "jag.interval=0s", "jag.interval=10"} {
		if _, err := headersOf(t, define); err == nil {
			t.Errorf("%s: expected an error", define)
		}
	}
}
