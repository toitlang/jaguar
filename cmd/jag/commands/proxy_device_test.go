// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"bytes"
	"sync"
	"testing"
	"time"

	"github.com/toitware/ubjson"
)

// fakeUart is the device side of a serial connection.
// It calls the handler for each packet, and sends the returned data.
type fakeUart struct {
	lock    sync.Mutex
	pending []byte
	output  chan []byte
	handler func(command byte, payload []byte) []byte
}

func (f *fakeUart) Write(data []byte) (int, error) {
	f.lock.Lock()
	defer f.lock.Unlock()
	f.pending = append(f.pending, data...)
	for len(f.pending) >= 2 {
		size := int(f.pending[0]) | int(f.pending[1])<<8
		if len(f.pending) < size+3 {
			break
		}
		packet := f.pending[2 : 2+size]
		f.pending = f.pending[size+3:]
		if response := f.handler(packet[0], packet[1:]); response != nil {
			f.output <- response
		}
	}
	return len(data), nil
}

func handleSync(payload []byte) []byte {
	return buildExpectedSyncResponse(int(payload[0]) | int(payload[1])<<8)
}

func startFakeUart(handler func(command byte, payload []byte) []byte) *uartDevice {
	fake := &fakeUart{output: make(chan []byte, 100), handler: handler}
	return newUartDevice(fake, &chanReader{ch: fake.output})
}

// runWithTimeout fails the test if the function takes too long.
func runWithTimeout(t *testing.T, timeout time.Duration, fn func() error) error {
	t.Helper()
	result := make(chan error, 1)
	go func() { result <- fn() }()
	select {
	case err := <-result:
		return err
	case <-time.After(timeout):
		t.Fatal("timed out")
		return nil
	}
}

func TestSyncDoesNotWaitAfterResponse(t *testing.T) {
	d := startFakeUart(func(command byte, payload []byte) []byte {
		return handleSync(payload)
	})
	start := time.Now()
	if err := runWithTimeout(t, 10*time.Second, d.Sync); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("sync took %v", elapsed)
	}
}

func TestReadWithExpiredDeadline(t *testing.T) {
	for i := 0; i < 100; i++ {
		ch := make(chan []byte, 1)
		ch <- []byte("data")
		reader := &chanReader{ch: ch}
		reader.SetReadDeadline(time.Now().Add(-time.Second))
		// Data that is already there must be returned.
		if _, err := reader.Read(nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSyncRepeatsRequest(t *testing.T) {
	requests := 0
	d := startFakeUart(func(command byte, payload []byte) []byte {
		requests++
		if requests == 1 {
			return []byte("some output\nwithout a sync response")
		}
		return append([]byte("\n"), handleSync(payload)...)
	})
	if err := runWithTimeout(t, 10*time.Second, d.Sync); err != nil {
		t.Fatal(err)
	}
}

func TestRequestAfterDeviceReset(t *testing.T) {
	pings := 0
	d := startFakeUart(func(command byte, payload []byte) []byte {
		if command == commandSync {
			return handleSync(payload)
		}
		pings++
		if pings == 1 {
			// The device was reset. It never sees the request, and announces itself.
			// The first two bytes look like the size of a large packet.
			return []byte("Jaguar endpoint: name (id)\n")
		}
		return []byte{1, 0, command, '\n'}
	})
	if err := runWithTimeout(t, 20*time.Second, d.Ping); err == nil {
		t.Fatal("expected an error")
	}
	// The next request must synchronize first.
	if err := runWithTimeout(t, 20*time.Second, d.Ping); err != nil {
		t.Fatal(err)
	}
}

func TestIdentityIsRefreshedAfterReset(t *testing.T) {
	version := "v1"
	output := make(chan []byte, 100)
	fake := &fakeUart{output: output, handler: func(command byte, payload []byte) []byte {
		if command == commandSync {
			return handleSync(payload)
		}
		encoded, err := ubjson.Marshal(map[string]interface{}{"name": "name", "id": "id", "sdkVersion": version})
		if err != nil {
			t.Error(err)
		}
		response := appendUint16Le(nil, uint16(len(encoded)+1))
		response = append(response, command)
		response = append(response, encoded...)
		return append(response, '\n')
	}}
	d := newUartDevice(fake, &chanReader{ch: output})
	if _, err := d.Identify(); err != nil {
		t.Fatal(err)
	}
	refreshed := []string{}
	d.SetIdentityHandler(func(identity *uartIdentity) {
		refreshed = append(refreshed, identity.SdkVersion)
	})
	if err := d.syncAndRefresh(); err != nil {
		t.Fatal(err)
	}
	if len(refreshed) != 0 {
		t.Fatalf("the identity was refreshed without a reset")
	}

	version = "v2"
	output <- []byte("Jaguar endpoint: name (id)\n")
	for i := 0; i < 2; i++ {
		if err := d.syncAndRefresh(); err != nil {
			t.Fatal(err)
		}
	}
	if len(refreshed) != 1 || refreshed[0] != "v2" {
		t.Fatalf("expected one refresh with the new version, got %v", refreshed)
	}
}

func TestInstall(t *testing.T) {
	// The fake doesn't split the image into packets, so handle the chunks here.
	image := bytes.Repeat([]byte{'x'}, 1300)
	received := 0
	fake := &chunkUart{output: make(chan []byte, 100), received: &received}
	d := newUartDevice(fake, &chanReader{ch: fake.output})
	err := runWithTimeout(t, 20*time.Second, func() error { return d.Run(map[string]interface{}{}, image) })
	if err != nil {
		t.Fatal(err)
	}
	if received != len(image) {
		t.Fatalf("expected %d bytes, got %d", len(image), received)
	}
}

// chunkUart accepts one run request, and acknowledges the chunks of the image.
type chunkUart struct {
	output   chan []byte
	request  []byte
	started  bool
	received *int
}

func (c *chunkUart) Write(data []byte) (int, error) {
	if c.started {
		*c.received += len(data)
		c.output <- []byte{responseAck, byte(len(data)), byte(len(data) >> 8)}
		return len(data), nil
	}
	c.request = append(c.request, data...)
	size := int(c.request[0]) | int(c.request[1])<<8
	if len(c.request) >= size+3 {
		c.started = true
		c.output <- []byte{1, 0, commandRun, '\n'}
	}
	return len(data), nil
}
