// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

//go:build !windows

package directory

import (
	"os"
	"syscall"
)

// copyOwner gives the file to the owner of the directory.
//
// The configuration files are only readable for their owner. If Jaguar runs
// with 'sudo', but with the home directory of the user, then the user could not
// read them anymore. Failures are ignored, as the owner only matters in that case.
func copyOwner(dir string, file string) {
	if os.Geteuid() != 0 {
		return
	}
	info, err := os.Stat(dir)
	if err != nil {
		return
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		os.Chown(file, int(stat.Uid), int(stat.Gid))
	}
}
