// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"

	"github.com/toitware/ubjson"
)

type fakeProxyDevice struct {
	pingCalls      int
	firmwareData   []byte
	installName    string
	installDefines map[string]interface{}
	installData    []byte
	runDefines     map[string]interface{}
	runData        []byte
}

func (f *fakeProxyDevice) Ping() error {
	f.pingCalls++
	return nil
}

func (f *fakeProxyDevice) ListContainers() ([]byte, error) {
	return []byte("{}"), nil
}

func (f *fakeProxyDevice) Config() ([]byte, error) {
	return []byte("{}"), nil
}

func (f *fakeProxyDevice) Uninstall(containerName string) error {
	return nil
}

func (f *fakeProxyDevice) Firmware(newFirmware []byte) error {
	f.firmwareData = append([]byte(nil), newFirmware...)
	return nil
}

func (f *fakeProxyDevice) Install(containerName string, defines map[string]interface{}, containerImage []byte) error {
	f.installName = containerName
	f.installDefines = defines
	f.installData = append([]byte(nil), containerImage...)
	return nil
}

func (f *fakeProxyDevice) Run(defines map[string]interface{}, image []byte) error {
	f.runDefines = defines
	f.runData = append([]byte(nil), image...)
	return nil
}

func newTestProxyHandler(t *testing.T) (*fakeProxyDevice, *uartIdentity, http.Handler) {
	t.Helper()
	dev := &fakeProxyDevice{}
	identity := &uartIdentity{
		Name:       "test-device",
		Id:         "device-123",
		Chip:       "esp32",
		SdkVersion: "v2.0.0-alpha.1",
	}
	proxied := &proxiedIdentity{address: "http://127.0.0.1:9000"}
	if err := proxied.Set(identity); err != nil {
		t.Fatalf("proxied.Set failed: %v", err)
	}
	return dev, identity, newProxyHandler(dev, proxied)
}

func TestProxyHandlerRequiresDeviceIdHeader(t *testing.T) {
	endpoints := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/ping"},
		{http.MethodGet, "/list"},
		{http.MethodGet, "/config"},
		{http.MethodPut, "/uninstall"},
		{http.MethodPut, "/firmware"},
		{http.MethodPut, "/install"},
		{http.MethodPut, "/run"},
	}

	for _, ep := range endpoints {
		t.Run("missing/"+ep.path, func(t *testing.T) {
			dev, identity, handler := newTestProxyHandler(t)
			req := httptest.NewRequest(ep.method, ep.path, nil)
			req.Header.Set(headerSdkVersion, identity.SdkVersion)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s %s without device ID: got %d, want %d", ep.method, ep.path, rec.Code, http.StatusForbidden)
			}
			if dev.pingCalls != 0 {
				t.Fatalf("expected device not to be called")
			}
		})

		t.Run("wrong/"+ep.path, func(t *testing.T) {
			_, identity, handler := newTestProxyHandler(t)
			req := httptest.NewRequest(ep.method, ep.path, nil)
			req.Header.Set(headerDeviceId, "wrong-device")
			req.Header.Set(headerSdkVersion, identity.SdkVersion)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s %s with wrong device ID: got %d, want %d", ep.method, ep.path, rec.Code, http.StatusForbidden)
			}
		})
	}

	t.Run("identify_allows_missing_headers", func(t *testing.T) {
		_, _, handler := newTestProxyHandler(t)
		req := httptest.NewRequest(http.MethodGet, "/identify", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /identify: got %d, want %d", rec.Code, http.StatusOK)
		}
	})
}

func TestProxyHandlerRequiresSDKHeader(t *testing.T) {
	for _, path := range []string{"/install", "/run"} {
		t.Run("missing/"+path, func(t *testing.T) {
			_, identity, handler := newTestProxyHandler(t)
			req := httptest.NewRequest(http.MethodPut, path, bytes.NewReader([]byte("img")))
			req.Header.Set(headerDeviceId, identity.Id)
			req.Header.Set(headerContainerName, "app")
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotAcceptable {
				t.Fatalf("PUT %s without SDK header: got %d, want %d", path, rec.Code, http.StatusNotAcceptable)
			}
		})

		t.Run("wrong/"+path, func(t *testing.T) {
			_, identity, handler := newTestProxyHandler(t)
			req := httptest.NewRequest(http.MethodPut, path, bytes.NewReader([]byte("img")))
			req.Header.Set(headerDeviceId, identity.Id)
			req.Header.Set(headerSdkVersion, "v0.0.0-other")
			req.Header.Set(headerContainerName, "app")
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotAcceptable {
				t.Fatalf("PUT %s with wrong SDK header: got %d, want %d", path, rec.Code, http.StatusNotAcceptable)
			}
		})
	}
}

func TestProxyHandlerBodyBounds(t *testing.T) {
	uploadPaths := []string{"/firmware", "/install", "/run"}

	newUploadRequest := func(identity *uartIdentity, path string, body []byte, contentLength int64) *http.Request {
		req := httptest.NewRequest(http.MethodPut, path, bytes.NewReader(body))
		req.ContentLength = contentLength
		req.Header.Set(headerDeviceId, identity.Id)
		req.Header.Set(headerSdkVersion, identity.SdkVersion)
		if path == "/install" {
			req.Header.Set(headerContainerName, "my-app")
		}
		return req
	}

	for _, path := range uploadPaths {
		t.Run("missing_or_negative_content_length/"+path, func(t *testing.T) {
			dev, identity, handler := newTestProxyHandler(t)
			req := newUploadRequest(identity, path, []byte("abc"), -1)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusLengthRequired {
				t.Fatalf("PUT %s with ContentLength=-1: got %d, want %d", path, rec.Code, http.StatusLengthRequired)
			}
			if dev.firmwareData != nil || dev.installData != nil || dev.runData != nil {
				t.Fatalf("expected device upload method not to be called")
			}
		})

		t.Run("oversized_content_length/"+path, func(t *testing.T) {
			dev, identity, handler := newTestProxyHandler(t)
			req := newUploadRequest(identity, path, nil, maxProxyBodySize+1)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("PUT %s with oversized ContentLength: got %d, want %d", path, rec.Code, http.StatusRequestEntityTooLarge)
			}
			if dev.firmwareData != nil || dev.installData != nil || dev.runData != nil {
				t.Fatalf("expected device upload method not to be called")
			}
		})

		t.Run("truncated_body/"+path, func(t *testing.T) {
			dev, identity, handler := newTestProxyHandler(t)
			req := newUploadRequest(identity, path, []byte("short"), 100)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("PUT %s with truncated body: got %d, want %d", path, rec.Code, http.StatusBadRequest)
			}
			if dev.firmwareData != nil || dev.installData != nil || dev.runData != nil {
				t.Fatalf("expected device upload method not to be called")
			}
		})
	}

	t.Run("spoofed_large_content_length_with_empty_body_does_not_prealloc", func(t *testing.T) {
		dev, identity, handler := newTestProxyHandler(t)
		req := newUploadRequest(identity, "/firmware", nil, maxProxyBodySize)
		rec := httptest.NewRecorder()

		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		handler.ServeHTTP(rec, req)
		runtime.ReadMemStats(&after)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("PUT /firmware with spoofed ContentLength and empty body: got %d, want %d", rec.Code, http.StatusBadRequest)
		}
		if dev.firmwareData != nil {
			t.Fatalf("expected Firmware not to be called")
		}
		allocated := after.TotalAlloc - before.TotalAlloc
		if allocated >= 1<<20 {
			t.Fatalf("spoofed ContentLength=%d allocated %d bytes (expected incremental read without prealloc)", maxProxyBodySize, allocated)
		}
	})

	t.Run("valid_uploads", func(t *testing.T) {
		dev, identity, handler := newTestProxyHandler(t)

		fwPayload := []byte("firmware-image-bytes")
		req := newUploadRequest(identity, "/firmware", fwPayload, int64(len(fwPayload)))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT /firmware: got %d, want %d", rec.Code, http.StatusOK)
		}
		if !bytes.Equal(dev.firmwareData, fwPayload) {
			t.Fatalf("firmware payload mismatch: got %q, want %q", dev.firmwareData, fwPayload)
		}

		installPayload := []byte("container-image-bytes")
		req = newUploadRequest(identity, "/install", installPayload, int64(len(installPayload)))
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT /install: got %d, want %d", rec.Code, http.StatusOK)
		}
		if dev.installName != "my-app" || !bytes.Equal(dev.installData, installPayload) {
			t.Fatalf("install mismatch: name=%q data=%q", dev.installName, dev.installData)
		}

		runPayload := []byte("run-image-bytes")
		req = newUploadRequest(identity, "/run", runPayload, int64(len(runPayload)))
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT /run: got %d, want %d", rec.Code, http.StatusOK)
		}
		if !bytes.Equal(dev.runData, runPayload) {
			t.Fatalf("run payload mismatch: got %q, want %q", dev.runData, runPayload)
		}
	})
}

func TestParseDeviceNetworkMalformedUBJSON(t *testing.T) {
	malformed := []struct {
		name string
		data []byte
	}{
		{"negative string length", []byte{'S', 'i', 0xff}},
		{"oob string length max int64", []byte{'S', 'L', 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}},
		{"unbounded array count", []byte{'[', '#', 'l', 0x7f, 0xff, 0xff, 0xff}},
		{"zero-byte typed array amplification", []byte{'[', '$', 'Z', '#', 'l', 0x7f, 0xff, 0xff, 0xff}},
		{"nested zero-byte array in payload", []byte{'{', 'U', 7, 'p', 'a', 'y', 'l', 'o', 'a', 'd', '{', 'U', 1, 'a', '[', '$', 'Z', '#', 'l', 0x7f, 0xff, 0xff, 0xff, '}', '}'}},
	}

	for _, tc := range malformed {
		t.Run(tc.name, func(t *testing.T) {
			dev, err := parseDeviceNetwork(tc.data)
			if err == nil {
				t.Fatalf("expected error for malformed UBJSON %s, got dev=%+v", tc.name, dev)
			}
		})
	}

	t.Run("valid_ubjson_identify", func(t *testing.T) {
		msg := map[string]interface{}{
			"method": "jaguar.identify",
			"payload": map[string]interface{}{
				"name":       "my-esp",
				"id":         "id-1",
				"chip":       "esp32",
				"sdkVersion": "v2.0.0",
				"address":    "http://127.0.0.1:9000",
				"wordSize":   4,
			},
		}
		encoded, err := ubjson.Marshal(msg)
		if err != nil {
			t.Fatalf("ubjson.Marshal failed: %v", err)
		}
		dev, err := parseDeviceNetwork(encoded)
		if err != nil {
			t.Fatalf("parseDeviceNetwork failed: %v", err)
		}
		if dev == nil || dev.ID() != "id-1" || dev.Name() != "my-esp" {
			t.Fatalf("unexpected device: %+v", dev)
		}
	})
}
