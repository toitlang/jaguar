// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"os"
	"regexp"
	"strings"

	"golang.org/x/term"
)

var deviceLogLine = regexp.MustCompile(`^(\[[^\]]+\]\s+)(DEBUG|INFO|WARN|WARNING|ERROR|FATAL)(:.*)$`)

const (
	ansiReset   = "\033[0m"
	ansiGray    = "\033[90m"
	ansiYellow  = "\033[33m"
	ansiRed     = "\033[31m"
	ansiMagenta = "\033[35m"
)

func deviceLogColorEnabled(forcePlain bool, noColor bool) bool {
	if forcePlain || noColor {
		return false
	}
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if term.IsTerminal(int(os.Stdout.Fd())) {
		return true
	}
	if os.Getenv("CLICOLOR_FORCE") != "" && os.Getenv("CLICOLOR_FORCE") != "0" {
		return true
	}
	return false
}

func colorizeDeviceLogLine(line string, enable bool) string {
	if !enable {
		return line
	}
	parts := deviceLogLine.FindStringSubmatch(line)
	if parts == nil {
		return line
	}
	levelColor := logLevelColor(parts[2])
	if levelColor == "" {
		return line
	}
	return parts[1] + levelColor + parts[2] + ansiReset + parts[3]
}

func logLevelColor(level string) string {
	switch strings.ToUpper(level) {
	case "DEBUG":
		return ansiGray
	case "INFO":
		return ""
	case "WARN", "WARNING":
		return ansiYellow
	case "ERROR", "FATAL":
		return ansiRed
	default:
		return ansiMagenta
	}
}
