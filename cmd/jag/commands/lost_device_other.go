// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

//go:build !linux && !darwin

package commands

import "time"

// setAcknowledgeTimeout does nothing, as Windows gives up after some seconds by
// default.
func setAcknowledgeTimeout(fd uintptr, timeout time.Duration) error {
	return nil
}
