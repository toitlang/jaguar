// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package directory

// copyOwner does nothing, as files inherit their permissions from the
// directory on Windows.
func copyOwner(dir string, file string) {}
