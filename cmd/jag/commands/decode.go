// Copyright (C) 2021 Toitware ApS. All rights reserved.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/mitchellh/mapstructure"
	"github.com/spf13/cobra"
	"github.com/toitlang/jaguar/cmd/jag/directory"
	"github.com/toitware/ubjson"
)

func DecodeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "decode <message>",
		Short: "Decode a stack trace received from a Jaguar device",
		Long: "Decode a stack trace received from a Jaguar device. Stack traces are encoded\n" +
			"using base64 and are easy to copy from the serial output.",
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			pretty, err := cmd.Flags().GetBool("force-pretty")
			if err != nil {
				return err
			}
			plain, err := cmd.Flags().GetBool("force-plain")
			if err != nil {
				return err
			}
			envelope, err := cmd.Flags().GetString("envelope")
			if err != nil {
				return err
			}
			return serialDecode(cmd.Context(), envelope, args[0], pretty, plain)
		},
	}
	cmd.Flags().BoolP("force-pretty", "r", false, "force output to use terminal graphics")
	cmd.Flags().BoolP("force-plain", "l", false, "force output to use plain ASCII text")
	cmd.Flags().String("envelope", "", "name or path of the firmware envelope")
	return cmd
}

func serialDecode(ctx context.Context, envelope string, message string, forcePretty bool, forcePlain bool) error {
	if strings.HasPrefix(message, "jag decode ") {
		return jagDecode(ctx, message[11:], forcePretty, forcePlain)
	} else if strings.HasPrefix(message, "Backtrace:") {
		return crashDecode(ctx, envelope, message)
	} else {
		return jagDecode(ctx, message, forcePretty, forcePlain)
	}
}

func jagDecode(ctx context.Context, base64Message string, forcePretty bool, forcePlain bool) error {
	sdk, err := GetSDK(ctx)
	if err != nil {
		return err
	}

	equalsIndex := strings.Index(base64Message, "=")
	if equalsIndex != -1 && !strings.HasSuffix(base64Message, "=") {
		// The = symbols that optionally indicate the end of the base64
		// encoding are not at the end.  Let's trim the junk off the end.
		if base64Message[equalsIndex+1] == '=' {
			// There might be two = signs at the end.
			equalsIndex++
		}
		base64Message = base64Message[0 : equalsIndex+1]
	} else {
		// Try to trim, based on the first index of something that is not
		// allowed in base64 encoding.
		i := 0
		for ; i < len(base64Message); i++ {
			c := base64Message[i]
			if 'a' <= c && c <= 'z' {
				continue
			}
			if 'A' <= c && c <= 'Z' {
				continue
			}
			if '0' <= c && c <= '9' {
				continue
			}
			if c == '+' || c == '/' || c == '=' {
				continue
			}
			break
		}
		base64Message = base64Message[0:i]
	}

	message, err := base64.StdEncoding.DecodeString(base64Message)
	if err != nil {
		return err
	}

	var decoded []interface{}
	if err = ubjson.Unmarshal(message, &decoded); err != nil {
		return fmt.Errorf("failed to parse message as ubjson, reason: %v", err)
	}

	if len(decoded) != 4 && len(decoded) != 5 {
		return fmt.Errorf("message did not have correct format")
	}

	i := 0
	if v, ok := decoded[i].(int64); !ok || rune(v) != 'X' {
		return fmt.Errorf("message did not have correct format")
	}
	i++

	_, ok := decoded[i].(string)
	if !ok {
		return fmt.Errorf("message did not have correct format")
	}
	i++

	if len(decoded) == 5 {
		if _, ok := decoded[i].(string); !ok {
			return fmt.Errorf("message did not have correct format")
		}
		i++
	}

	var programIdBytes []byte
	if mapstructure.Decode(decoded[i], &programIdBytes) != nil {
		return fmt.Errorf("message did not have correct format")
	}

	programId, err := uuid.FromBytes(programIdBytes)
	if err != nil {
		return fmt.Errorf("failed to parse program id: %v", err)
	}

	snapshotsPaths, err := directory.GetSnapshotsPaths()
	if err != nil {
		return err
	}
	snapshot := ""
	for _, path := range snapshotsPaths {
		candidate := filepath.Join(path, programId.String()+".snapshot")
		if snapshot == "" {
			// Remember the first candidate so we use it in the error message if
			// we don't find any snapshot.
			snapshot = candidate
		}
		_, err := os.Stat(candidate)
		if err == nil || !errors.Is(err, os.ErrNotExist) {
			snapshot = candidate
			break
		}
	}

	pretty := "--no-force-pretty"
	if forcePretty {
		pretty = "--force-pretty"
	}
	plain := "--no-force-plain"
	if forcePlain {
		plain = "--force-plain"
	}

	var decodeCommand *exec.Cmd = sdk.SystemMessage(ctx, base64Message, pretty, plain)
	isMissingSnapshot := false
	if programId != uuid.Nil {
		if _, err := os.Stat(snapshot); errors.Is(err, os.ErrNotExist) {
			isMissingSnapshot = true
		} else {
			decodeCommand = sdk.SystemMessage(ctx, "--snapshot", snapshot, base64Message, pretty, plain)
		}
	} else {

	}

	decodeCommand.Stderr = os.Stderr
	decodeCommand.Stdout = os.Stdout

	err = decodeCommand.Run()
	if err == nil && isMissingSnapshot {
		// Inform the user that they could get better output if they had the snapshot.
		fmt.Fprintf(os.Stderr, "No such file: %s\n", snapshot)
		return fmt.Errorf("cannot decode stacktrace without snapshot for program: %s", programId.String())
	}
	return err
}

func crashDecode(ctx context.Context, envelope string, backtrace string) error {
	info := GetInfo(ctx)
	sdk, err := GetSDK(ctx)
	if err != nil {
		return err
	}

	if envelope == "" {
		envelope = "esp32"
	}

	// If the given envelope is a path, just use it.
	var envelopePath string
	if _, err := os.Stat(envelope); err == nil {
		envelopePath = envelope
	} else {
		envelopePath, err = GetCachedFirmwareEnvelopePath(ctx, info.Version, sdk.Version, envelope)
		if err != nil {
			return err
		}
	}

	firmwareElf, err := ExtractFirmware(ctx, sdk, envelopePath, "elf", nil)
	if err != nil {
		return err
	}
	defer os.Remove(firmwareElf.Name())

	objdump, err := exec.LookPath("xtensa-esp32-elf-objdump")
	if err != nil {
		objdump, err = exec.LookPath("objdump")
	}
	if err != nil {
		return err
	}
	stacktraceCommand := sdk.Stacktrace(ctx, "--objdump", objdump, "--backtrace", backtrace, firmwareElf.Name())
	stacktraceCommand.Stderr = os.Stderr
	stacktraceCommand.Stdout = os.Stdout
	fmt.Println("Crash in native code:")
	fmt.Println(backtrace)
	return stacktraceCommand.Run()
}

// The scanner's default limit of 64KB is too small for large system messages,
// such as heap dumps.
const maxLineSize = 1024 * 1024

// newLineScanner creates a scanner that returns the lines of the reader.
// If a line is too long returns it in pieces, whereas the default scanner
// would stop.
func newLineScanner(reader io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(nil, maxLineSize)
	scanner.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		advance, token, err := bufio.ScanLines(data, atEOF)
		if advance == 0 && len(data) >= maxLineSize {
			return len(data), data, nil
		}
		return advance, token, err
	})
	return scanner
}

type Decoder struct {
	scanner  *bufio.Scanner
	context  context.Context
	envelope string
}

func NewDecoder(scanner *bufio.Scanner, ctx context.Context, envelope string) *Decoder {
	return &Decoder{scanner, ctx, envelope}
}

func (d *Decoder) decode(forcePretty bool, forcePlain bool, noColor bool) {
	colorLogs := deviceLogColorEnabled(forcePlain, noColor)
	POSTPONED_LINES := map[string]bool{
		"----": true,
		"Received a Toit system message. Executing the command below will": true,
		"make it human readable:": true,
	}

	Version := ""
	envelope := d.envelope

	postponed := []string{}

	for d.scanner.Scan() {
		// Check if context has been canceled (e.g., by Ctrl+C signal handler)
		select {
		case <-d.context.Done():
			return
		default:
		}

		// Get next line from device (or simulator) console.
		line := d.scanner.Text()
		versionPrefix := "[toit] INFO: starting <v"
		if strings.HasPrefix(line, versionPrefix) && strings.HasSuffix(line, ">") {
			Version = line[len(versionPrefix) : len(line)-1]
		}
		if chip := chipFromRomMessage(line); chip != "" && d.envelope == "" {
			// The addresses of native backtraces are different for each chip.
			envelope = chip
		}
		if _, contains := POSTPONED_LINES[line]; contains {
			postponed = append(postponed, line)
		} else {
			separator := strings.Repeat("*", 78)
			if strings.HasPrefix(line, "jag decode ") || strings.HasPrefix(line, "Backtrace:") {
				fmt.Printf("\n%s\n", separator)
				if Version != "" {
					fmt.Printf("Decoding by `jag`, device has version <%s>\n", Version)
					fmt.Printf("%s\n", separator)
				}
				if err := serialDecode(d.context, envelope, line, forcePretty, forcePlain); err != nil {
					if len(postponed) != 0 {
						fmt.Println(strings.Join(postponed, "\n"))
						postponed = []string{}
					}
					fmt.Println(line)
					fmt.Println("jag: Failed to decode line.")
				} else {
					postponed = []string{}
				}
				fmt.Printf("%s\n\n", separator)
			} else {
				if len(postponed) != 0 {
					fmt.Println(strings.Join(postponed, "\n"))
					postponed = []string{}
				}
				fmt.Println(colorizeDeviceLogLine(line, colorLogs))
			}
		}
	}
}

// The ROM of all chips after the ESP32 prints a line like "ESP-ROM:esp32s3-20210327"
// when the chip starts.
const romMessagePrefix = "ESP-ROM:"

// chipFromRomMessage returns the name of the chip if the line is the message that
// its ROM prints. Otherwise returns "".
func chipFromRomMessage(line string) string {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, romMessagePrefix) {
		return ""
	}
	chip := strings.SplitN(line[len(romMessagePrefix):], "-", 2)[0]
	if !strings.HasPrefix(chip, "esp32") {
		return ""
	}
	return chip
}
