// Copyright (C) 2024 Toitware ApS. All rights reserved.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A small HTTP server that can be used to communicate with the device through
// the UART.

const (
	// The URL for the favicon.
	faviconURL = "https://toitlang.github.io/jaguar/device-files/chip.svg"
	// The URL for the chip image.
	chipURL = "https://toitlang.github.io/jaguar/device-files/chip.svg"
	// The URL for the style sheet.
	styleURL = "https://toitlang.github.io/jaguar/device-files/style.css"

	headerDeviceId          = "X-Jaguar-Device-ID"
	headerSdkVersion        = "X-Jaguar-SDK-Version"
	headerWifiDisabled      = "X-Jaguar-Wifi-Disabled"
	headerContainerName     = "X-Jaguar-Container-Name"
	headerContainerTimeout  = "X-Jaguar-Container-Timeout"
	headerContainerInterval = "X-Jaguar-Container-Interval"

	defineJagDisabled = "jag.disabled"
	defineJagWifi     = "jag.wifi"
	defineJagTimeout  = "jag.timeout"
	defineJagInterval = "jag.interval"

	udpIdentifyPort = 1990
	// Broadcast.
	udpIdentifyAddress = "255.255.255.255"

	maxProxyBodySize = 16 << 20
)

type proxyDevice interface {
	Ping() error
	ListContainers() ([]byte, error)
	Config() ([]byte, error)
	Uninstall(containerName string) error
	Firmware(newFirmware []byte) error
	Install(containerName string, defines map[string]interface{}, containerImage []byte) error
	Run(defines map[string]interface{}, image []byte) error
}

func runProxyServer(ud *uartDevice, identity *uartIdentity) error {
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		return err
	}
	defer listener.Close()

	// Get the local IP and the dynamically assigned port.
	localAddr := listener.Addr().(*net.TCPAddr)
	localIP, err := getLanIp()
	if err != nil {
		return err
	}
	localPort := localAddr.Port

	proxied := &proxiedIdentity{address: "http://" + localIP + ":" + strconv.Itoa(localPort)}
	if err := proxied.Set(identity); err != nil {
		return err
	}
	ud.SetIdentityHandler(func(identity *uartIdentity) {
		if *identity == *proxied.Get() {
			return
		}
		if err := proxied.Set(identity); err != nil {
			fmt.Println("Failed to update the identity of the proxied device:", err)
			return
		}
		fmt.Printf("[jaguar.uart] INFO: the proxied device is now '%s' (id: '%s').\n", identity.Name, identity.Id)
	})

	mux := newProxyHandler(ud, proxied)

	// Simulate a log print from the device.
	fmt.Printf("[jaguar.uart] INFO: running Jaguar device '%s' (id: '%s'), proxied through 'http://%s:%d'.\n", identity.Name, identity.Id, localIP, localPort)
	err = broadcastIdentity(proxied)
	if err != nil {
		return err
	}
	return http.Serve(listener, mux)
}

func newProxyHandler(ud proxyDevice, proxied *proxiedIdentity) http.Handler {
	checkValidDeviceId := func(w http.ResponseWriter, r *http.Request) bool {
		identity := proxied.Get()
		deviceId := r.Header.Get(headerDeviceId)
		if deviceId == "" || deviceId != identity.Id {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte("Device has id '" + identity.Id + "', jag is trying to talk to '" + deviceId + "'.\n"))
			// TODO(florian): this print should be a log.
			fmt.Println("Denied request: Header '" + headerDeviceId + "' has value '" + deviceId + "' but expected '" + identity.Id + "'.")
			return false
		}
		return true
	}

	checkSameSDK := func(w http.ResponseWriter, r *http.Request) bool {
		identity := proxied.Get()
		sdkVersion := r.Header.Get(headerSdkVersion)
		if sdkVersion == "" || sdkVersion != identity.SdkVersion {
			w.WriteHeader(http.StatusNotAcceptable)
			w.Write([]byte("Device has SDK version '" + identity.SdkVersion + "', jag has '" + sdkVersion + "'.\n"))
			// TODO(florian): this print should be a log.
			fmt.Println("Denied request: Header '" + headerSdkVersion + "' has value '" + sdkVersion + "' but expected '" + identity.SdkVersion + "'.")
			return false
		}
		return true
	}

	checkIsPut := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPut {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return false
		}
		return true
	}

	readBody := func(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
		if r.ContentLength < 0 {
			w.WriteHeader(http.StatusLengthRequired)
			return nil, false
		}
		if r.ContentLength > maxProxyBodySize {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return nil, false
		}
		if r.Body == nil {
			if r.ContentLength == 0 {
				return []byte{}, true
			}
			w.WriteHeader(http.StatusBadRequest)
			return nil, false
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, r.ContentLength))
		if err != nil || int64(len(data)) != r.ContentLength {
			w.WriteHeader(http.StatusBadRequest)
			return nil, false
		}
		return data, true
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/identify", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Content-Type", "application/json")
		w.Write(proxied.Payload())
	})
	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		if !checkValidDeviceId(w, r) {
			return
		}
		err := ud.Ping()
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/list", func(w http.ResponseWriter, r *http.Request) {
		if !checkValidDeviceId(w, r) {
			return
		}
		encodedContainers, err := ud.ListContainers()
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Add("Content-Type", "application/ubjson")
		w.Header().Add("Content-Length", strconv.Itoa(len(encodedContainers)))
		w.Write(encodedContainers)
	})
	mux.HandleFunc("/config", func(w http.ResponseWriter, r *http.Request) {
		if !checkValidDeviceId(w, r) {
			return
		}
		encodedConfig, err := ud.Config()
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Add("Content-Type", "application/ubjson")
		w.Header().Add("Content-Length", strconv.Itoa(len(encodedConfig)))
		w.Write(encodedConfig)
	})
	mux.HandleFunc("/uninstall", func(w http.ResponseWriter, r *http.Request) {
		if !checkValidDeviceId(w, r) || !checkIsPut(w, r) {
			return
		}
		containerName := r.Header.Get(headerContainerName)
		if containerName == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		err := ud.Uninstall(containerName)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/firmware", func(w http.ResponseWriter, r *http.Request) {
		if !checkValidDeviceId(w, r) || !checkIsPut(w, r) {
			return
		}
		firmwareImage, ok := readBody(w, r)
		if !ok {
			return
		}
		err := ud.Firmware(firmwareImage)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/install", func(w http.ResponseWriter, r *http.Request) {
		if !checkValidDeviceId(w, r) || !checkSameSDK(w, r) || !checkIsPut(w, r) {
			return
		}
		containerName := r.Header.Get(headerContainerName)
		if containerName == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defines := extractDefines(r)
		containerImage, ok := readBody(w, r)
		if !ok {
			return
		}
		err := ud.Install(containerName, defines, containerImage)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/run", func(w http.ResponseWriter, r *http.Request) {
		if !checkValidDeviceId(w, r) || !checkSameSDK(w, r) || !checkIsPut(w, r) {
			return
		}
		defines := extractDefines(r)
		image, ok := readBody(w, r)
		if !ok {
			return
		}
		err := ud.Run(defines, image)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// Catchall handler.
		if strings.HasSuffix(r.URL.Path, ".html") ||
			strings.HasSuffix(r.URL.Path, ".css") ||
			strings.HasSuffix(r.URL.Path, ".ico") {
			serveBrowser(proxied.Get(), w, r)
		} else {
			w.WriteHeader(http.StatusNotFound)
		}
	})

	return mux
}

// proxiedIdentity is the identity of the proxied device. It changes if the
// device gets a new firmware.
type proxiedIdentity struct {
	address string

	lock     sync.Mutex
	identity *uartIdentity
	payload  []byte
}

func (p *proxiedIdentity) Set(identity *uartIdentity) error {
	payload, err := createIdentityPayload(identity, p.address)
	if err != nil {
		return err
	}
	p.lock.Lock()
	defer p.lock.Unlock()
	p.identity = identity
	p.payload = payload
	return nil
}

func (p *proxiedIdentity) Get() *uartIdentity {
	p.lock.Lock()
	defer p.lock.Unlock()
	return p.identity
}

// Payload returns the message that is sent to other computers.
func (p *proxiedIdentity) Payload() []byte {
	p.lock.Lock()
	defer p.lock.Unlock()
	return p.payload
}

func createIdentityPayload(identity *uartIdentity, address string) ([]byte, error) {
	jsonIdentity := map[string]interface{}{
		"method": "jaguar.identify",
		"payload": map[string]interface{}{
			"name":       identity.Name,
			"id":         identity.Id,
			"chip":       identity.Chip,
			"sdkVersion": identity.SdkVersion,
			"address":    address,
			"wordSize":   4,
			"proxied":    true,
		},
	}
	return json.Marshal(jsonIdentity)
}

func broadcastIdentity(proxied *proxiedIdentity) error {
	// Create a goroutine to send the payload every 200ms.
	go func() {
		for {
			// Create a UDP address for broadcasting (use broadcast IP)
			addr, err := net.ResolveUDPAddr("udp", udpIdentifyAddress+":"+strconv.Itoa(udpIdentifyPort))
			if err != nil {
				// Sleep for a few seconds and try again.
				time.Sleep(5 * time.Second)
				continue
			}

			// Create a UDP connection
			conn, err := net.DialUDP("udp", nil, addr)
			if err != nil {
				// Sleep for a few seconds and try again.
				time.Sleep(5 * time.Second)
				continue
			}

			ticker := time.NewTicker(200 * time.Millisecond)

			for range ticker.C {
				_, err := conn.Write(proxied.Payload())
				if err != nil {
					println("Error broadcasting payload:", err.Error())
					ticker.Stop()
					conn.Close()
					// Try to reconnect.
					break
				}
			}
		}
	}()
	return nil
}

func extractDefines(r *http.Request) map[string]interface{} {
	defines := map[string]interface{}{}
	if r.Header.Get(headerWifiDisabled) != "" {
		defines[defineJagWifi] = false
	}
	if r.Header.Get(headerContainerTimeout) != "" {
		val := r.Header.Get(headerContainerTimeout)
		// Parse the integer value.
		if timeout, err := strconv.Atoi(val); err == nil {
			defines[defineJagTimeout] = timeout
		}
	}
	if r.Header.Get(headerContainerInterval) != "" {
		val := r.Header.Get(headerContainerInterval)
		// Pass the interval string directly.
		defines[defineJagInterval] = val
	}
	return defines
}

func serveBrowser(identity *uartIdentity, w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/" || r.URL.Path == "/index.html" {
		w.Header().Add("Content-Type", "text/html")
		w.Write([]byte(`
<html>
<head>
	<link rel="stylesheet" href="` + styleURL + `">
	<title>` + identity.Name + ` (Jaguar device)</title>
</head>
<body>
	<div class="box">
		<section class="text-center">
			<img src="` + chipURL + `" alt="Picture of an embedded device" width=200>
		</section>
		<h1 class="mt-40">` + uartName(identity.Name) + `</h1>
		<p class="text-center">Jaguar device</p>
		<p class="mt-40">Device proxied through 'jag monitor'.</p>
		<p class="hr mt-40"></p>
		<section class="grid grid-cols-2 mt-20">
			<p>SDK</p>
			<p><b class="text-black">` + identity.SdkVersion + `</b></p>
		</section>
		<p class="hr mt-20"></p>
		<p class="mt-40">Run code on this device using</p>
		<b><a href="https://github.com/toitlang/jaguar">&gt; jag run -d ` + uartName(identity.Name) + ` hello.toit</a></b>
	</div>
</body>
</html>
`))
	} else if r.URL.Path == "/favicon.ico" {
		// Redirect to the default favicon.
		http.Redirect(w, r, faviconURL, http.StatusFound)
	} else {
		w.WriteHeader(http.StatusNotFound)
	}
}
