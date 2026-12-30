// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"strings"
	"testing"
)

func TestLineScanner(t *testing.T) {
	long := strings.Repeat("x", 100_000)
	tooLong := strings.Repeat("y", maxLineSize+10)
	scanner := newLineScanner(strings.NewReader("first\n" + long + "\r\n\n" + tooLong + "\nlast"))
	expected := []string{"first", long, "", tooLong[:maxLineSize], tooLong[maxLineSize:], "last"}
	for i, line := range expected {
		if !scanner.Scan() {
			t.Fatalf("scanner stopped before line %d: %v", i, scanner.Err())
		}
		if scanner.Text() != line {
			t.Fatalf("line %d: expected %d bytes, got %d", i, len(line), len(scanner.Text()))
		}
	}
	if scanner.Scan() {
		t.Fatalf("unexpected line with %d bytes", len(scanner.Text()))
	}
	if scanner.Err() != nil {
		t.Fatal(scanner.Err())
	}
}
