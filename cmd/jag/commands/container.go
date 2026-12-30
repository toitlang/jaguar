// Copyright (C) 2022 Toitware ApS. All rights reserved.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func ContainerCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "container",
		Short: "Manipulate the set of installed containers on a device",
		Long: "Manipulate the set of installed containers on a device.\n" +
			"Installed containers run on boot and are primarily used to provide\n" +
			"services and drivers to applications.",
	}

	cmd.AddCommand(ContainerListCmd())
	cmd.AddCommand(ContainerInstallCmd())
	cmd.AddCommand(ContainerUninstallCmd())
	return cmd
}

func ContainerListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:  "list",
		Args: cobra.ExactArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			deviceSelect, err := parseDeviceFlag(cmd)
			if err != nil {
				return err
			}

			ctx := cmd.Context()
			sdk, err := GetSDK(ctx)
			if err != nil {
				return err
			}

			device, err := GetDevice(ctx, sdk, false, deviceSelect)
			if err != nil {
				return err
			}

			containers, err := device.ContainerList(ctx, sdk)
			if err != nil {
				return err
			}

			// Compute the column lengths for all columns except for the last.
			deviceNameLength := max(len("DEVICE"), len(device.Name()))
			idLength := len("IMAGE")
			for id := range containers {
				idLength = max(idLength, len(id))
			}

			fmt.Println(padded("DEVICE", deviceNameLength) + padded("IMAGE", idLength) + "NAME")
			for id, name := range containers {
				fmt.Println(padded(device.Name(), deviceNameLength) + padded(id, idLength) + name)
			}
			return nil
		},
	}

	cmd.Flags().StringP("device", "d", "", "use device with a given name, id, or address")
	return cmd
}

// checkContainerName returns an error if the name is the one of Jaguar on the device.
// Replacing or uninstalling that container stops Jaguar, and nobody can reach the
// device until it is reset. Older devices don't check it themselves.
func checkContainerName(name string) error {
	if name == "jaguar" {
		return fmt.Errorf("the container 'jaguar' is Jaguar itself and can't be replaced or uninstalled")
	}
	return nil
}

func ContainerInstallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use: "install <name> <file>",
		Long: "Install a container on a device.\n" +
			"Installed containers run when they are installed, and on boot.\n" +
			"\n" +
			"The following define flags have a special meaning:\n" +
			"	'-D jag.wifi=false': Disable Jaguar's WiFi-based HTTP server while the\n" +
			"     container is running.\n" +
			"	'-D jag.timeout': Set the timeout for Jaguar to wait for the program to\n" +
			"     finish. The value can be a number of seconds or a duration string.\n" +
			"     If jag.wifi=false is set, then the default is 10 seconds.\n" +
			"     Timeouts have no effect while a UART proxy is active or Jaguar is in\n" +
			"     UART-only mode.\n" +
			"	'-D jag.interval' (or --interval):Interval for container starts\n" +
			"     (e.g., '30s', '5m', '1h'). When specified, Jaguar will start the\n" +
			"     container at the specified interval if it has previously exited.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			name := args[0]
			if err := checkContainerName(name); err != nil {
				return err
			}

			deviceSelect, err := parseDeviceFlag(cmd)
			if err != nil {
				return err
			}

			programAssetsPath, err := GetProgramAssetsPath(cmd.Flags(), "assets")
			if err != nil {
				return err
			}

			entrypoint := args[1]
			if stat, err := os.Stat(entrypoint); err != nil {
				if os.IsNotExist(err) {
					return fmt.Errorf("no such file or directory: '%s'", entrypoint)
				}
				return fmt.Errorf("can't stat file '%s', reason: %w", entrypoint, err)
			} else if stat.IsDir() {
				return fmt.Errorf("can't run directory: '%s'", entrypoint)
			}

			optimizationLevel := -1
			if cmd.Flags().Changed("optimization-level") {
				optimizationLevel, err = cmd.Flags().GetInt("optimization-level")
				if err != nil {
					return err
				}
			}

			sdk, err := GetSDK(ctx)
			if err != nil {
				return err
			}

			device, err := GetDevice(ctx, sdk, true, deviceSelect)
			if err != nil {
				return err
			}

			defines, err := parseDefineFlags(cmd, "define")
			if err != nil {
				return err
			}

			if cmd.Flags().Changed("interval") {
				intervalStr, err := cmd.Flags().GetString("interval")
				if err != nil {
					return err
				}
				if intervalStr != "" {
					_, err := time.ParseDuration(intervalStr)
					if err != nil {
						return fmt.Errorf("invalid interval format '%s': %w", intervalStr, err)
					}

					if defines == nil {
						defines = make(map[string]interface{})
					}

					defines["jag.interval"] = intervalStr
				}
			}

			return InstallFile(cmd, device, sdk, name, entrypoint, defines, programAssetsPath, optimizationLevel)
		},
	}

	cmd.Flags().StringP("device", "d", "", "use device with a given name, id, or address")
	cmd.Flags().StringArrayP("define", "D", nil, "define settings to control container on device")
	cmd.Flags().String("assets", "", "attach assets to the container")
	cmd.Flags().IntP("optimization-level", "O", -1, "optimization level")
	cmd.Flags().String("interval", "", "interval for container starts")
	return cmd
}

func ContainerUninstallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:  "uninstall <name>",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			name := args[0]
			if err := checkContainerName(name); err != nil {
				return err
			}

			deviceSelect, err := parseDeviceFlag(cmd)
			if err != nil {
				return err
			}

			sdk, err := GetSDK(ctx)
			if err != nil {
				return err
			}

			device, err := GetDevice(ctx, sdk, true, deviceSelect)
			if err != nil {
				return err
			}

			fmt.Printf("Uninstalling container '%s' on '%s' ...\n", name, device.Name())
			return uninstallContainer(ctx, sdk, device, name, os.Stderr)
		},
	}

	cmd.Flags().StringP("device", "d", "", "use device with a given name, id, or address")
	return cmd
}

// uninstallContainer uninstalls the container and writes a warning if the device doesn't
// have it. The device itself only logs that, and answers as if all went well.
// Not an error, so that scripts can uninstall a container that may not exist.
func uninstallContainer(ctx context.Context, sdk *SDK, device Device, name string, warnings io.Writer) error {
	containers, listErr := device.ContainerList(ctx, sdk)
	if err := device.ContainerUninstall(ctx, sdk, name); err != nil {
		return err
	}
	if listErr != nil {
		return nil
	}
	for _, installed := range containers {
		if installed == name {
			return nil
		}
	}
	fmt.Fprintf(warnings, "Warning: there was no container '%s' on '%s'\n", name, device.Name())
	return nil
}

func padded(prefix string, total int) string {
	return prefix + strings.Repeat(" ", 3+total-len(prefix))
}

func max(x int, y int) int {
	if x > y {
		return x
	} else {
		return y
	}
}
