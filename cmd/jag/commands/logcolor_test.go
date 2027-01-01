// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import "testing"

func TestColorizeDeviceLogLine(t *testing.T) {
	line := "[lb.ble] DEBUG: Starting BLE scan"
	colored := colorizeDeviceLogLine(line, true)
	if colored == line {
		t.Fatalf("expected color escape sequences, got plain %q", colored)
	}
	if !containsANSI(colored) {
		t.Fatalf("expected ANSI codes in %q", colored)
	}
	plain := colorizeDeviceLogLine(line, false)
	if plain != line {
		t.Fatalf("expected unchanged line, got %q", plain)
	}
}

func TestColorizeDeviceLogLineLevels(t *testing.T) {
	for _, level := range []string{"DEBUG", "WARN", "ERROR"} {
		line := "[tag] " + level + ": message"
		colored := colorizeDeviceLogLine(line, true)
		if colored == line {
			t.Fatalf("level %s: expected color, got %q", level, colored)
		}
	}
	info := colorizeDeviceLogLine("[tag] INFO: message", true)
	if info != "[tag] INFO: message" {
		t.Fatalf("INFO lines stay uncolored, got %q", info)
	}
}

func containsANSI(s string) bool {
	for _, r := range s {
		if r == '\033' {
			return true
		}
	}
	return false
}
