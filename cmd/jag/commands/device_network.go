// Copyright (C) 2024 Toitware ApS. All rights reserved.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/libp2p/go-reuseport"
	"github.com/toitware/ubjson"
)

type DeviceNetwork struct {
	DeviceBase
	proxied bool
}

func NewDeviceNetworkFromJson(data map[string]interface{}) (*DeviceNetwork, error) {
	// Print the data object for debugging:
	return &DeviceNetwork{
		DeviceBase: DeviceBase{
			id:         stringOr(data, "id", ""),
			name:       stringOr(data, "name", ""),
			chip:       stringOr(data, "chip", "esp32"),
			sdkVersion: stringOr(data, "sdkVersion", ""),
			wordSize:   intOr(data, "wordSize", 4),
			address:    stringOr(data, "address", ""),
		},
		proxied: boolOr(data, "proxied", false),
	}, nil
}

func (d DeviceNetwork) String() string {
	proxied := ""
	if d.proxied {
		proxied = ", proxied"
	}
	return fmt.Sprintf("%s (address: %s, %d-bit%s)", d.Name(), d.Address(), d.WordSize()*8, proxied)
}

func (d DeviceNetwork) ToJson() map[string]interface{} {
	return map[string]interface{}{
		"id":         d.ID(),
		"name":       d.Name(),
		"chip":       d.Chip(),
		"sdkVersion": d.SDKVersion(),
		"wordSize":   d.WordSize(),
		"address":    d.Address(),
		"proxied":    d.proxied,
	}
}

func (d DeviceNetwork) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.ToJson())
}

func (d DeviceNetwork) MarshalYAML() (interface{}, error) {
	return d.ToJson(), nil
}

// deviceClient is the HTTP client for the communication with devices.
var deviceClient = newDeviceClient()

func newDeviceClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = deviceProxy
	dialer := &net.Dialer{
		// The same values as in the default transport.
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(network, address string, conn syscall.RawConn) error {
			return conn.Control(func(fd uintptr) {
				// The connection also works without the timeout.
				_ = setAcknowledgeTimeout(fd, lostDeviceTimeout)
			})
		},
	}
	transport.DialContext = dialer.DialContext
	return &http.Client{Transport: transport}
}

// deviceProxy returns the proxy for a request to a device.
//
// Proxies are meant for the Internet and can't reach devices in the local
// network.
func deviceProxy(request *http.Request) (*url.URL, error) {
	ip := net.ParseIP(request.URL.Hostname())
	if ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return nil, nil
	}
	return http.ProxyFromEnvironment(request)
}

const (
	pingTimeout = 3000 * time.Millisecond

	// lostDeviceTimeout is the time after which a device counts as lost, if it
	// doesn't acknowledge the data that was sent to it.
	//
	// It must be longer than the breaks that a device makes while it writes to
	// its flash or connects to the WiFi again.
	lostDeviceTimeout = 60 * time.Second
)

// newRequest creates a request to the device, with the device ID and SDK
// version headers set.
func (d DeviceNetwork) newRequest(ctx context.Context, sdk *SDK, method string, path string, body io.Reader) (*http.Request, error) {
	// If the device is on the same machine (proxied) use "localhost" instead of the
	// public IP. This is more stable on Windows machines.
	// Without a LAN IP the device can still be reachable, for example if it is
	// simulated on this machine.
	address := d.Address()
	if lanIp, err := getLanIp(); err == nil && strings.HasPrefix(address, "http://"+lanIp+":") {
		address = "http://localhost:" + strings.TrimPrefix(address, "http://"+lanIp+":")
	}
	req, err := http.NewRequestWithContext(ctx, method, address+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set(JaguarDeviceIDHeader, d.ID())
	req.Header.Set(JaguarSDKVersionHeader, sdk.Version)
	return req, nil
}

func (d DeviceNetwork) Ping(ctx context.Context, sdk *SDK) bool {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	req, err := d.newRequest(ctx, sdk, "GET", "/ping", nil)
	if err != nil {
		return false
	}
	res, err := deviceClient.Do(req)
	if err != nil {
		return false
	}

	io.ReadAll(res.Body) // Avoid closing connection prematurely.
	return res.StatusCode == http.StatusOK
}

func (d DeviceNetwork) SendCode(ctx context.Context, sdk *SDK, request string, b []byte, headersMap map[string]string) error {
	req, err := d.newRequest(ctx, sdk, "PUT", request, bytes.NewReader(b))
	if err != nil {
		return err
	}
	for key, value := range headersMap {
		req.Header.Set(key, value)
	}
	// Set a crc32 header of the bytes.
	req.Header.Set(JaguarCRC32Header, fmt.Sprintf("%d", crc32.ChecksumIEEE(b)))

	res, err := deviceClient.Do(req)
	if err != nil {
		return err
	}

	io.ReadAll(res.Body) // Avoid closing connection prematurely.
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("got non-OK from device: %s", res.Status)
	}

	return nil
}

func (d DeviceNetwork) ContainerList(ctx context.Context, sdk *SDK) (map[string]string, error) {
	req, err := d.newRequest(ctx, sdk, "GET", "/list", nil)
	if err != nil {
		return nil, err
	}
	res, err := deviceClient.Do(req)
	if err != nil {
		return nil, err
	}

	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("got non-OK from device: %s", res.Status)
	}

	var unmarshalled map[string]string
	if err = ubjson.Unmarshal(body, &unmarshalled); err != nil {
		if err = json.Unmarshal(body, &unmarshalled); err != nil {
			return nil, err
		}
	}

	return unmarshalled, nil
}

func (d DeviceNetwork) GetConfig(ctx context.Context, sdk *SDK) (*DeviceConfig, error) {
	req, err := d.newRequest(ctx, sdk, "GET", "/config", nil)
	if err != nil {
		return nil, err
	}
	res, err := deviceClient.Do(req)
	if err != nil {
		return nil, err
	}

	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("got non-OK from device: %s", res.Status)
	}

	var config DeviceConfig
	if err = ubjson.Unmarshal(body, &config); err != nil {
		return nil, err
	}
	return &config, nil
}

func (d DeviceNetwork) ContainerUninstall(ctx context.Context, sdk *SDK, name string) error {
	req, err := d.newRequest(ctx, sdk, "PUT", "/uninstall", nil)
	if err != nil {
		return err
	}
	req.Header.Set(JaguarContainerNameHeader, name)
	res, err := deviceClient.Do(req)
	if err != nil {
		return err
	}

	io.ReadAll(res.Body) // Avoid closing connection prematurely.
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("got non-OK from device: %s", res.Status)
	}
	return nil
}

func (d DeviceNetwork) UpdateFirmware(ctx context.Context, sdk *SDK, b []byte) error {
	var reader = NewProgressReader(bytes.NewReader(b), int64(len(b)))
	req, err := d.newRequest(ctx, sdk, "PUT", "/firmware", reader)
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(b))
	defer fmt.Print("\n\n")
	res, err := deviceClient.Do(req)
	if err != nil {
		return err
	}

	io.ReadAll(res.Body) // Avoid closing connection prematurely.
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("got non-OK from device: %s", res.Status)
	}

	return nil
}

func Identify(ctx context.Context, ds deviceSelect) ([]Device, error) {
	if ds == nil || ds.Address() == "" {
		return nil, fmt.Errorf("no device address provided")
	}
	addr := ds.Address()
	if !strings.Contains(addr, ":") {
		addr = addr + ":" + fmt.Sprint(scanHttpPort)
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+addr+"/identify", nil)
	if err != nil {
		return nil, err
	}
	res, err := deviceClient.Do(req)
	if err != nil {
		return nil, err
	}
	buf, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("got non-OK from device: %s", res.Status)
	}
	dev, err := parseDeviceNetwork(buf)
	if err != nil {
		return nil, fmt.Errorf("failed to parse identify. reason %w", err)
	} else if dev == nil {
		return nil, fmt.Errorf("invalid identify response")
	}
	// Use the provided address. This way we can tunnel through the device.
	dev.address = "http://" + addr
	return []Device{dev}, nil
}

func ScanNetwork(ctx context.Context, ds deviceSelect, port uint) ([]Device, error) {
	pc, err := reuseport.ListenPacket("udp4", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, err
	}
	defer pc.Close()
	if deadline, ok := ctx.Deadline(); ok {
		if err := pc.SetDeadline(deadline); err != nil {
			return nil, err
		}
	}

	devices := map[string]Device{}
looping:
	for {
		select {
		case <-ctx.Done():
			err := ctx.Err()
			if err == context.DeadlineExceeded {
				break looping
			}
			return nil, err
		default:
		}

		buf := make([]byte, 1024)
		n, _, err := pc.ReadFrom(buf)
		if err != nil {
			if isTimeoutError(err) {
				break looping
			}
			return nil, err
		}

		dev, err := parseDeviceNetwork(buf[:n])
		if err != nil {
			fmt.Println("Failed to parse identify", err)
		} else if dev != nil {
			devices[dev.Address()] = dev
		}
	}

	var res []Device
	for _, d := range devices {
		res = append(res, d)
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Name() < res[j].Name() })
	return res, nil
}

type udpMessage struct {
	Method  string                 `json:"method"`
	Payload map[string]interface{} `json:"payload"`
}

func parseDeviceNetwork(bytes []byte) (*DeviceNetwork, error) {
	var msg udpMessage
	if err := ubjson.Unmarshal(bytes, &msg); err != nil {
		if err := json.Unmarshal(bytes, &msg); err != nil {
			return nil, fmt.Errorf("could not parse message: %s. Reason: %w", string(bytes), err)

		}
	}

	if msg.Method != "jaguar.identify" {
		return nil, nil
	}

	return NewDeviceNetworkFromJson(msg.Payload)
}

func isTimeoutError(err error) bool {
	e, ok := err.(net.Error)
	return ok && e.Timeout()
}
