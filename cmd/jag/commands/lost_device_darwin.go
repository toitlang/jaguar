// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"syscall"
	"time"
)

// setAcknowledgeTimeout makes the TCP connection fail if the other side doesn't
// acknowledge data for the given time.
func setAcknowledgeTimeout(fd uintptr, timeout time.Duration) error {
	const tcpRxtConnDropTime = 0x80 // TCP_RXT_CONNDROPTIME, in seconds.
	return syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, tcpRxtConnDropTime, int(timeout.Seconds()))
}
