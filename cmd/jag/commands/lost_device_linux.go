// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"syscall"
	"time"
)

// setAcknowledgeTimeout makes the TCP connection fail if the other side doesn't
// acknowledge data for the given time. The default is about 15 minutes.
func setAcknowledgeTimeout(fd uintptr, timeout time.Duration) error {
	const tcpUserTimeout = 0x12 // TCP_USER_TIMEOUT, in milliseconds.
	return syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, tcpUserTimeout, int(timeout.Milliseconds()))
}
