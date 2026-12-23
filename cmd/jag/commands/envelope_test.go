// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/iotest"
	"time"
)

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

// serveDownloads answers all requests of the test with the bodies that the
// given function returns.
func serveDownloads(t *testing.T, body func() io.Reader) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	previous := http.DefaultClient.Transport
	http.DefaultClient.Transport = roundTripper(func(request *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(body()),
			Request:    request,
		}, nil
	})
	t.Cleanup(func() { http.DefaultClient.Transport = previous })
}

func compress(t *testing.T, content []byte) []byte {
	var buffer bytes.Buffer
	// Without compression, so that the size of the data is what is expected.
	writer, err := gzip.NewWriterLevel(&buffer, gzip.NoCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func checkOnlyFile(t *testing.T, path string) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != filepath.Base(path) {
			t.Errorf("unexpected file '%s' in the cache", entry.Name())
		}
	}
}

func TestParallelEnvelopeDownloads(t *testing.T) {
	envelope := bytes.Repeat([]byte("envelope"), 100_000)
	compressed := compress(t, envelope)
	var mutex sync.Mutex
	downloads := 0
	serveDownloads(t, func() io.Reader {
		mutex.Lock()
		defer mutex.Unlock()
		downloads++
		// Let each download start while the previous one is running.
		delay := time.Duration(downloads) * 20 * time.Millisecond
		half := len(compressed) / 2
		return io.MultiReader(
			delayedReader(delay),
			bytes.NewReader(compressed[:half]),
			delayedReader(50*time.Millisecond),
			bytes.NewReader(compressed[half:]))
	})

	var group sync.WaitGroup
	for i := 0; i < 4; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			path, err := GetCachedFirmwareEnvelopePath(context.Background(), "v1.0.0", "v2.0.0", "esp32")
			if err != nil {
				t.Error(err)
				return
			}
			content, err := os.ReadFile(path)
			if err != nil {
				t.Error(err)
			} else if !bytes.Equal(content, envelope) {
				t.Errorf("the envelope is damaged: got %d bytes, want %d", len(content), len(envelope))
			}
		}()
	}
	group.Wait()

	path, err := getFirmwareEnvelopePath("v1.0.0", "v2.0.0", "esp32")
	if err != nil {
		t.Fatal(err)
	}
	checkOnlyFile(t, path)
}

type delayedReader time.Duration

func (r delayedReader) Read([]byte) (int, error) {
	time.Sleep(time.Duration(r))
	return 0, io.EOF
}

func TestInterruptedDownloads(t *testing.T) {
	serveDownloads(t, func() io.Reader {
		return io.MultiReader(
			bytes.NewReader([]byte("# Name, Type, SubType, Offset, Size\n")),
			iotest.ErrReader(errors.New("connection lost")))
	})
	// The second attempt must not use the result of the first one.
	for i := 0; i < 2; i++ {
		if path, err := getCachedPartitionTablePath(context.Background(), "v1.0.0", "v2.0.0", "table"); err == nil {
			t.Fatalf("got '%s' for an interrupted download", path)
		}
	}
}

func TestLeftoverDownloadsAreRemoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "firmware.envelope")
	leftover := path + ".123.tmp"
	if err := os.WriteFile(leftover, nil, 0644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(leftover, old, old); err != nil {
		t.Fatal(err)
	}
	err := writeCacheFile(path, func(path string) error {
		return os.WriteFile(path, []byte("content"), 0644)
	})
	if err != nil {
		t.Fatal(err)
	}
	checkOnlyFile(t, path)
}

func TestDamagedArchive(t *testing.T) {
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	content := []byte("some content")
	if err := writer.WriteHeader(&tar.Header{Name: "toit/file", Mode: 0644, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	extract := func(compressed []byte) error {
		reader, err := newGZipReader(io.NopCloser(bytes.NewReader(compressed)))
		if err != nil {
			t.Fatal(err)
		}
		return extractTarFile(reader, t.TempDir(), "toit/")
	}

	compressed := compress(t, archive.Bytes())
	if err := extract(compressed); err != nil {
		t.Fatal(err)
	}
	compressed[bytes.Index(compressed, content)] ^= 1
	if err := extract(compressed); err == nil {
		t.Fatal("extracted a damaged archive")
	}
}
