// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import "testing"

func TestChipFromRomMessage(t *testing.T) {
	tests := map[string]string{
		"ESP-ROM:esp32s3-20210327":            "esp32s3",
		"ESP-ROM:esp32s2-rc4-20191025":        "esp32s2",
		"ESP-ROM:esp32c3-api1-20210207\r":     "esp32c3",
		"ESP-ROM:":                            "",
		"ESP-ROM:something":                   "",
		"ets Jul 29 2019 12:21:46":            "",
		"[toit] INFO: starting <v2.0.0>":      "",
		"The output of a program: ESP-ROM:es": "",
	}
	for line, expected := range tests {
		if actual := chipFromRomMessage(line); actual != expected {
			t.Errorf("chipFromRomMessage(%q) = %q, want %q", line, actual, expected)
		}
	}
}
