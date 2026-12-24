// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/toitlang/jaguar/cmd/jag/directory"
)

// TestJaguarContainer tests that Jaguar itself can't be replaced or uninstalled.
func TestJaguarContainer(t *testing.T) {
	// Without the check, the commands fail as there isn't any SDK.
	t.Setenv(directory.ToitRepoPathEnv, t.TempDir())
	t.Setenv(directory.UserConfigPathEnv, filepath.Join(t.TempDir(), "config.yaml"))

	ctx := SetInfo(context.Background(), Info{Version: "v1.0.0", SDKVersion: "v2.0.0"})
	for _, test := range []struct {
		cmd  *cobra.Command
		args []string
	}{
		{ContainerInstallCmd(), []string{"jaguar", "container_test.go"}},
		{ContainerUninstallCmd(), []string{"jaguar"}},
	} {
		test.cmd.SetArgs(test.args)
		err := test.cmd.ExecuteContext(ctx)
		if err == nil || !strings.Contains(err.Error(), "is Jaguar itself") {
			t.Errorf("'%s jaguar' returned %v", test.cmd.Name(), err)
		}
	}
}
