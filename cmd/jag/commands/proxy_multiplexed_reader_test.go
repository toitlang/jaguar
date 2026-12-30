// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"bufio"
	"encoding/base64"
	"io"
	"strings"
	"testing"
	"time"
)

// readAllMultiplexed splits the input and returns the output and the messages.
func readAllMultiplexed(t *testing.T, input io.Reader) (string, string) {
	t.Helper()
	output, messages := multiplexReader(input)
	messagesResult := make(chan string, 1)
	outputResult := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(messages)
		messagesResult <- string(data)
	}()
	go func() {
		data, _ := io.ReadAll(output)
		outputResult <- string(data)
	}()
	timeout := time.After(5 * time.Second)
	var results [2]string
	for i, c := range []chan string{outputResult, messagesResult} {
		select {
		case results[i] = <-c:
		case <-timeout:
			t.Fatal("timed out")
		}
	}
	return results[0], results[1]
}

func encodeMessage(data string) string {
	return MagicToken + base64.StdEncoding.EncodeToString([]byte(data)) + "\n"
}

func TestMultiplexReaderSplitsMessages(t *testing.T) {
	input := "line 1\n" + encodeMessage("message 1") + "Jaguar\n" + encodeMessage("message 2") + "line 3\n"
	for _, reader := range []io.Reader{
		strings.NewReader(input),
		// Reads one byte at a time.
		&slowReader{data: []byte(input)},
	} {
		output, messages := readAllMultiplexed(t, reader)
		if output != "line 1\nJaguar\nline 3\n" {
			t.Errorf("unexpected output: %q", output)
		}
		if messages != "message 1message 2" {
			t.Errorf("unexpected messages: %q", messages)
		}
	}
}

func TestMultiplexReaderInvalidMessage(t *testing.T) {
	broken := MagicToken + "AB*D\n"
	output, messages := readAllMultiplexed(t, strings.NewReader("line 1\n"+broken+encodeMessage("message")+"line 2\n"))
	if output != "line 1\n"+broken+"line 2\n" {
		t.Errorf("unexpected output: %q", output)
	}
	if messages != "message" {
		t.Errorf("unexpected messages: %q", messages)
	}
}

func TestMultiplexReaderWholeToken(t *testing.T) {
	input := MagicToken[:len(MagicToken)-1] + "9AAAA\n"
	output, messages := readAllMultiplexed(t, strings.NewReader(input))
	if output != input {
		t.Errorf("unexpected output: %q", output)
	}
	if messages != "" {
		t.Errorf("unexpected messages: %q", messages)
	}
}

func TestMultiplexReaderLongLines(t *testing.T) {
	lines := []string{"short", strings.Repeat("0123456789", 1000), "last"}
	output, _ := multiplexReader(strings.NewReader(strings.Join(lines, "\n") + "\n"))
	// The scanner stops if a read returns more bytes than it asked for.
	scanner := bufio.NewScanner(output)
	for _, line := range lines {
		if !scanner.Scan() {
			t.Fatalf("scanner stopped: %v", scanner.Err())
		}
		if scanner.Text() != line {
			t.Fatalf("expected %d bytes, got %d", len(line), len(scanner.Text()))
		}
	}
}

func TestMultiplexReaderLongMessage(t *testing.T) {
	message := strings.Repeat("0123456789", 1000)
	_, messages := multiplexReader(strings.NewReader(encodeMessage(message)))
	reader := bufio.NewReader(messages)
	if first, err := reader.ReadByte(); err != nil || first != message[0] {
		t.Fatalf("unexpected first byte %d: %v", first, err)
	}
	rest := make([]byte, len(message)-1)
	if _, err := io.ReadFull(reader, rest); err != nil {
		t.Fatal(err)
	}
	if string(rest) != message[1:] {
		t.Fatal("the message was modified")
	}
}

type slowReader struct {
	data []byte
}

func (r *slowReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	p[0] = r.data[0]
	r.data = r.data[1:]
	return 1, nil
}
