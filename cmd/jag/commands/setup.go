// Copyright (C) 2021 Toitware ApS. All rights reserved.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/spf13/cobra"
	"github.com/toitlang/jaguar/cmd/jag/directory"
)

func getToitSDKURL(version string) (string, error) {
	currOS := runtime.GOOS
	currARCH := runtime.GOARCH
	selector := ""
	if currOS == "darwin" {
		selector = "macos"
	} else if currOS == "linux" {
		if currARCH == "amd64" {
			selector = "linux-x64"
		} else if currARCH == "arm" {
			selector = "linux-armv7"
		} else if currARCH == "arm64" {
			selector = "linux-aarch64"
		} else {
			return "", fmt.Errorf("unsupported architecture %s for Linux", currARCH)
		}
	} else if currOS == "windows" {
		if currARCH == "amd64" {
			selector = "windows-x64"
		} else {
			return "", fmt.Errorf("unsupported architecture %s for Windows", currARCH)
		}
	} else {
		return "", fmt.Errorf("unsupported OS %s", currOS)
	}
	return fmt.Sprintf("https://github.com/toitlang/toit/releases/download/%s/toit-%s.tar.gz", version, selector), nil
}

func getAssetsURL(version string) string {
	return fmt.Sprintf("https://github.com/toitlang/jaguar/releases/download/%s/assets.tar.gz", version)
}

func SetupCmd(info Info) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Setup the Toit SDK",
		Long: "Setup the Toit SDK by downloading the necessary bits from https://github.com/toitlang/toit.\n" +
			"The downloaded SDK is stored locally in a subdirectory of your home folder.",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			jagVersion := info.Version

			printPath, err := cmd.Flags().GetString("print-path")
			if err != nil {
				return err
			}
			if printPath == "assets" {
				assetsPath, err := directory.GetAssetsCachePath(jagVersion)
				if err != nil {
					return err
				}
				fmt.Println(assetsPath)
				return nil
			}
			if printPath == "sdk" {
				sdkPath, err := directory.GetSDKCachePath(jagVersion)
				if err != nil {
					return err
				}
				fmt.Println(sdkPath)
				return nil
			}
			if printPath != "" {
				return fmt.Errorf("invalid value for --print-path: %s", printPath)
			}

			check, err := cmd.Flags().GetBool("check")
			if err != nil {
				return err
			}

			if check {
				if _, err := GetSDK(ctx); err != nil {
					return err
				}

				if _, err := directory.GetJaguarSnapshotPath(jagVersion); err != nil {
					return err
				}

				fmt.Println("Jaguar setup is valid.")
				return nil
			}

			sdkPath, err := directory.GetSDKCachePath(info.Version)
			if err != nil {
				return err
			}
			downloaderPath := filepath.Join(sdkPath, "JAGUAR")
			os.Remove(downloaderPath)

			if err := downloadSdk(ctx, info.Version, info.SDKVersion); err != nil {
				return err
			}

			skipAssets, err := cmd.Flags().GetBool("skip-assets")
			if err != nil {
				return err
			}
			if !skipAssets {
				if err := downloadAssets(ctx, info.Version); err != nil {
					return err
				}
			}

			downloaderBytes, err := json.Marshal(&info)
			if err != nil {
				return err
			}

			if err := os.WriteFile(downloaderPath, downloaderBytes, 0666); err != nil {
				return err
			}

			fmt.Printf("Successfully setup Jaguar %s with Toit SDK %s.\n", info.Version, info.SDKVersion)

			cfg, err := directory.GetUserConfig()
			if err != nil {
				return err
			}
			keepOld := false
			if cmd.Flags().Changed("keep-old") {
				keepOld, err = cmd.Flags().GetBool("keep-old")
				if err != nil {
					return err
				}
			} else if cfg.IsSet(CacheCfgKey + "." + CacheKeepOldCfgKey) {
				keepOld = cfg.GetBool(CacheCfgKey + "." + CacheKeepOldCfgKey)
			}
			if !keepOld {
				oldPaths, err := directory.GetOldCachePaths(jagVersion)
				if err != nil {
					return err
				}
				for _, path := range oldPaths {
					fmt.Printf("Removing old Jaguar cache at %s\n", path)
					if err := os.RemoveAll(path); err != nil {
						// The setup itself succeeded. On Windows, files can't be removed
						// while they are used, for example by the language server.
						fmt.Fprintf(os.Stderr, "Warning: couldn't remove the old cache: %v\n", err)
					}
				}
			}
			return nil
		},
	}
	cmd.AddCommand(SetupSdkCmd(info))
	cmd.Flags().BoolP("check", "c", false, "if set, will check the local setup")
	cmd.Flags().BoolP("skip-assets", "s", false, "if set, will skip the assets download")
	cmd.Flags().MarkHidden("skip-assets")
	cmd.Flags().String("print-path", "", "if set to assets|sdk, will print the assets|sdk path")
	cmd.Flags().MarkHidden("print-path")
	cmd.Flags().Bool("keep-old", false, "keep old SDK versions (persistent: 'jag config cache set-keep-old')")
	return cmd
}

func SetupSdkCmd(info Info) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sdk <directory>",
		Short: "Setup just the SDK",
		Long: "Download the SDK and extract it into the given directory. The directory\n" +
			"must be empty or not exist yet.",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			if len(args) != 1 {
				return fmt.Errorf("takes exactly one argument")
			}
			if err := checkEmptyDirectory(args[0]); err != nil {
				return err
			}
			if err := downloadSdkTo(ctx, info.SDKVersion, args[0]); err != nil {
				return err
			}
			return nil
		},
	}
	return cmd
}

// checkEmptyDirectory returns an error if something exists at the given path that
// would be lost if the path was replaced.
func checkEmptyDirectory(path string) error {
	entries, err := os.ReadDir(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("the directory '%s' is not empty.\nChoose a different directory, or delete it first if it contains an old SDK", path)
	}
	return nil
}

func downloadAssets(ctx context.Context, version string) error {
	assetsPath, err := directory.GetAssetsCachePath(version)
	if err != nil {
		return err
	}

	assetsURL := getAssetsURL(version)
	fmt.Printf("Downloading Jaguar assets from %s ...\n", assetsURL)
	bundle, err := download(ctx, assetsURL)
	if err != nil {
		return err
	}

	gzipReader, err := newGZipReader(bundle)
	if err != nil {
		bundle.Close()
		return fmt.Errorf("failed to read Jaguar assets as gzip file: %w", err)
	}
	defer gzipReader.Close()

	if err := os.RemoveAll(assetsPath); err != nil {
		return err
	}

	if err := os.MkdirAll(assetsPath, 0755); err != nil {
		return err
	}

	if err := extractTarFile(gzipReader, assetsPath, "assets/"); err != nil {
		return fmt.Errorf("failed to extract Jaguar assets, reason: %w", err)
	}

	fmt.Println("Successfully installed Jaguar assets into", assetsPath)
	return nil
}

func downloadSdk(ctx context.Context, jagVersion string, version string) error {
	sdkPath, err := directory.GetSDKCachePath(jagVersion)
	if err != nil {
		return err
	}
	return downloadSdkTo(ctx, version, sdkPath)
}

func downloadSdkTo(ctx context.Context, version string, sdkPath string) error {
	sdkURL, err := getToitSDKURL(version)
	if err != nil {
		return err
	}
	fmt.Printf("Downloading Toit SDK from %s ...\n", sdkURL)
	sdk, err := download(ctx, sdkURL)
	if err != nil {
		return err
	}

	gzipReader, err := newGZipReader(sdk)
	if err != nil {
		sdk.Close()
		return fmt.Errorf("failed to read the Toit SDK artifact as gzip file: %w", err)
	}
	defer gzipReader.Close()

	if err := os.RemoveAll(sdkPath); err != nil {
		return err
	}

	if err := os.MkdirAll(sdkPath, 0755); err != nil {
		return err
	}

	if err := extractTarFile(gzipReader, sdkPath, "toit/"); err != nil {
		return fmt.Errorf("failed to extract the Toit SDK, reason: %w", err)
	}
	gzipReader.Close()
	fmt.Println("Successfully installed Toit SDK into", sdkPath)
	return nil
}
