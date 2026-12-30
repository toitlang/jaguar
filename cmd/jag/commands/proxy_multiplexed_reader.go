// Copyright (C) 2024 Toitware ApS. All rights reserved.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"bytes"
	"encoding/base64"
	"io"
	"os"
	"time"
)

const (
	MagicToken = "Jag15261520"
)

// multiplexReader takes an io.Reader and returns two readers.
// The first reader contains usual output and also gets any error.
// The second reader contains the out-of-band messages, marked with the MagicToken.
func multiplexReader(input io.Reader) (reader1, reader2 *chanReader) {
	// Create channels for communicating data to readers.
	ch1 := make(chan []byte, 100)
	ch2 := make(chan []byte, 100)
	errc := make(chan error, 1)

	go func() {
		defer close(ch1)
		defer close(ch2)

		acc := []byte{}
		chunk := make([]byte, 1024)
	ReadLoop:
		for {
			count, err := input.Read(chunk)
			if err != nil {
				errc <- err
				ch1 <- nil
				ch2 <- nil
				return
			}
			acc = append(acc, chunk[:count]...)
		SearchMagic:
			for len(acc) > 0 {
				// Find the magic token in the accumulated data.
				// Start by looking for the first byte of the token.
				idx := bytes.IndexByte(acc, MagicToken[0])
				if idx == -1 {
					// No magic token found, send all accumulated data to reader2.
					ch1 <- acc
					acc = []byte{}
					break
				}
				// Send all data up to the first byte of the token to reader2.
				if idx > 0 {
					ch1 <- acc[:idx]
					acc = acc[idx:]
				}
				// Check if the rest of the token is in the accumulated data.
				i := 0
				for ; i < len(MagicToken); i++ {
					if i >= len(acc) {
						break
					}
					if acc[i] != MagicToken[i] {
						// Doesn't match.
						// Try again from the next byte.
						ch1 <- acc[:i+1]
						acc = acc[i+1:]
						continue SearchMagic
					}
				}
				// We have a magic token, or at least the beginning of it.
				if len(acc) < len(MagicToken) {
					// Not enough data to check the rest of the token.
					// Read more.
					continue ReadLoop
				}
				afterMagic := acc[len(MagicToken):]
				// Find the end of the packet.
				newLineIndex := bytes.IndexByte(afterMagic, '\n')
				if newLineIndex == -1 {
					// Read more.
					continue ReadLoop
				}
				// Send the data to reader1.
				encodedData := afterMagic[:newLineIndex]
				data, err := base64.StdEncoding.DecodeString(string(encodedData))
				if err != nil {
					// Not a valid message. Treat it like any other output.
					packetSize := len(MagicToken) + newLineIndex + 1
					ch1 <- acc[:packetSize]
					acc = acc[packetSize:]
					continue SearchMagic
				}
				ch2 <- data
				acc = afterMagic[newLineIndex+1:]
				continue SearchMagic
			}
		}
	}()

	reader1 = &chanReader{ch: ch1, errc: errc}
	reader2 = &chanReader{ch: ch2}

	return reader1, reader2
}

// chanReader implements io.Reader by reading from a channel
type chanReader struct {
	ch   <-chan []byte
	errc <-chan error
	// The part of the last chunk that didn't fit into the buffer of the caller.
	rest []byte

	deadline time.Time
}

// SetReadDeadline sets the deadline for following calls to Read.
// They return os.ErrDeadlineExceeded if there isn't any data until then.
// A zero value means that Read doesn't time out.
func (cr *chanReader) SetReadDeadline(deadline time.Time) {
	cr.deadline = deadline
}

// Read reads the available data into p.
// If p is nil, discards the data instead.
func (cr *chanReader) Read(p []byte) (n int, err error) {
	if len(cr.rest) > 0 {
		return cr.consume(p, cr.rest), nil
	}

	var data []byte
	var ok bool
	select {
	case data, ok = <-cr.ch:
	default:
		// Only look at the deadline if there isn't any data. If both are ready,
		// then 'select' picks one of them randomly.
		var timeout <-chan time.Time
		if !cr.deadline.IsZero() {
			timer := time.NewTimer(time.Until(cr.deadline))
			defer timer.Stop()
			timeout = timer.C
		}
		select {
		case data, ok = <-cr.ch:
		case <-timeout:
			return 0, os.ErrDeadlineExceeded
		}
	}
	if !ok {
		return 0, io.EOF
	}

	if data == nil {
		if cr.errc == nil {
			return 0, io.EOF
		}
		return 0, <-cr.errc
	}

	return cr.consume(p, data), nil
}

func (cr *chanReader) consume(p []byte, data []byte) int {
	if p == nil {
		cr.rest = nil
		return len(data)
	}
	n := copy(p, data)
	cr.rest = data[n:]
	return n
}

func (cr *chanReader) HasData() bool {
	return len(cr.rest) > 0 || len(cr.ch) > 0
}
