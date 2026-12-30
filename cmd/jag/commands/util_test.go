// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"encoding/json"
	"testing"

	"github.com/spf13/cobra"
)

func TestDefineValues(t *testing.T) {
	// From the argument to the JSON that is sent to the device.
	tests := map[string]string{
		"1234567890123456789":            "1234567890123456789",
		"-1234567890123456789":           "-1234567890123456789",
		"[{\"id\":1234567890123456789}]": "[{\"id\":1234567890123456789}]",
		"499":                            "499",
		"1.5":                            "1.5",
		"true":                           "true",
		"null":                           "null",
		"text":                           "\"text\"",
		"1 2":                            "\"1 2\"",
		"1e999":                          "\"1e999\"",
	}
	for argument, expected := range tests {
		cmd := &cobra.Command{}
		cmd.Flags().StringArray("define", nil, "")
		if err := cmd.Flags().Set("define", "x="+argument); err != nil {
			t.Fatal(err)
		}
		defines, err := parseDefineFlags(cmd, "define")
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(defines["x"])
		if err != nil {
			t.Fatal(err)
		}
		if string(encoded) != expected {
			t.Errorf("%s: got %s, want %s", argument, encoded, expected)
		}
	}
}
