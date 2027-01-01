// Copyright (C) 2021 Toitware ApS. All rights reserved.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

import crypto.crc
import http
import io
import log
import reader
import uuid
import monitor

import encoding.tison
import encoding.ubjson

import system
import system.assets
import system.containers
import system.firmware

import .container-registry
import .network
import .schedule
import .uart

interface Endpoint:
  run device/Device -> none
  name -> string
  uses-network -> bool

// Defines recognized by Jaguar for /run and /install requests.
JAG-WIFI ::= "jag.wifi"
JAG-TIMEOUT  ::= "jag.timeout"
JAG-INTERVAL ::= "jag.interval"
JAG-DISABLE-UDP ::= "jag.disable-udp"
JAG-UART-ONLY ::= "jag.uart-only"

logger ::= log.Logger log.INFO-LEVEL log.DefaultTarget --name="jaguar"
flash-mutex ::= monitor.Mutex

firmware-is-validation-pending / bool := firmware.is-validation-pending
firmware-is-upgrade-pending / bool := false

/**
Jaguar can run containers while the network for Jaguar is disabled. You can
  enable this behavior by using `jag run -D jag.wifi=false ...` when
  starting the container. Use this mode to test how your apps behave
  when they run with no pre-established network.

We keep track of the state through the global $wifi-manager variable.
*/
class NetworkManager:
  signal_/monitor.Signal ::= monitor.Signal
  network-endpoints_/int := 0
  network-disabled-requests_/int := 0

  serve device/Device endpoint/Endpoint -> none:
    uses-network := endpoint.uses-network
    if uses-network:
      signal_.wait: network-disabled-requests_ == 0
      network-endpoints_++
      signal_.raise
    try:
      endpoint.run device
    finally:
      if uses-network:
        network-endpoints_--
        signal_.raise

  network-is-disabled -> bool:
    return network-disabled-requests_ > 0

  /** Disables the network. Does nothing if the network is not enabled. */
  disable-network -> none:
    network-disabled-requests_++
    signal_.raise
    // Wait for the network to be down.
    signal_.wait: network-endpoints_ == 0

  /**
  Enables the network.

  If there were multiple $disable-network calls, there must be
    a similar number of $enable-network calls to re-enable the network.
  */
  enable-network -> none:
    network-disabled-requests_--
    signal_.raise

  wait-for-request-to-disable-network -> none:
    signal_.wait: network-disabled-requests_ > 0

wifi-manager / NetworkManager ::= NetworkManager

// The installed and named containers are kept in a registry backed
// by the flash (on the device).
registry_ / ContainerRegistry ::= ContainerRegistry
uart-only_/bool := false

main arguments:
  device := Device.parse arguments
  uart-only_ = (device.config.get JAG-UART-ONLY) == true
  endpoints := []
  if not uart-only_:
    endpoints.add (EndpointHttp logger)
  uart-config := device.config.get "endpointUart"
  if uart-config: endpoints.add (EndpointUart --config=uart-config --logger=logger)
  main device endpoints

main device/Device endpoints/List:
  try:
    // We try to start all installed containers, but we catch any
    // exceptions that might occur from that to avoid blocking
    // the Jaguar functionality in case something is off.
    catch --trace: run-installed-containers
    // We are now ready to start Jaguar.
    serve device endpoints
  finally: | is-exception exception |
    // We shouldn't be able to get here without an exception having
    // been thrown, but we play it defensively and force an exception
    // if that should ever happen.
    if not is-exception: unreachable
    // Jaguar runs as a critical container, so an uncaught exception
    // will cause the system to reboot.
    logger.error "rebooting due to $exception.value"

run-installed-containers -> none:
  registry_.do: | name/string image/uuid.Uuid defines/Map? |
    // One broken container must not prevent the others from starting.
    catch --trace: start-image image "started" name defines

serve device/Device endpoints/List -> none:
  if endpoints.size == 1:
    serve-endpoint device endpoints.first
    return

  lambdas := endpoints.map: | endpoint/Endpoint | ::
    serve-endpoint device endpoint
  Task.group lambdas

serve-endpoint device/Device endpoint/Endpoint -> none:
  while true:
    attempts ::= 3
    failures := 0
    while failures < attempts:
      exception := catch:
        // If the endpoint needs network it might be blocked by the network
        // manager until the endpoint is allowed to use the network.
        wifi-manager.serve device endpoint

      if firmware-is-upgrade-pending: firmware.upgrade

      if endpoint.uses-network and wifi-manager.network-is-disabled:
        // If we were asked to shut down because the network was
        // disabled we may have gotten an exception. Ignore it.
        exception = null

      // Log exceptions and count the failures so we can back off
      // and avoid excessive attempts to re-open the network.
      if exception:
        failures++
        logger.warn "running Jaguar failed due to '$exception' ($failures/$attempts)"

    // If we need to validate the firmware and we've failed to do so
    // in the first round of attempts, we roll back to the previous
    // firmware right away.
    if firmware-is-validation-pending:
      logger.error "firmware update was rejected after failing to connect or validate"
      firmware.rollback
    backoff := Duration --s=5
    logger.info "backing off for $backoff"
    sleep backoff

validation-mutex / monitor.Mutex ::= monitor.Mutex
validate-firmware --reason/string -> none:
  validation-mutex.do:
    if firmware-is-validation-pending:
      if firmware.validate:
        logger.info "firmware update validated" --tags={"reason": reason}
        firmware-is-validation-pending = false
      else:
        logger.error "firmware update failed to validate"

/// The firmware config and the Jaguar config of the $device.
config-payload device/Device -> Map:
  return {
    "firmware": get-firmware-config_,
    "jaguar": device.config,
  }

/// The decoded firmware config, or an empty map if there is none.
get-firmware-config_ -> Map:
  encoded := firmware.config.ubjson
  if encoded.is-empty: return {:}
  return ubjson.decode encoded

class Device:
  id/uuid.Uuid
  name/string
  port/int
  chip/string
  config/Map

  constructor --.id --.name --.port --.chip --.config:

  static parse arguments -> Device:
    config := {:}
    if system.platform == system.PLATFORM-FREERTOS:
      assets.decode.get "config" --if-present=: | encoded |
        catch: config = tison.decode encoded

    id/uuid.Uuid? := null
    if arguments.size >= 2:
      id = uuid.Uuid.parse arguments[1]
    else:
      id = config.get "id" --if-present=: uuid.Uuid.parse it

    name/string? := null
    if arguments.size >= 3:
      name = arguments[2]
    else:
      name = config.get "name"

    port := HTTP-PORT
    if arguments.size >= 1:
      port = int.parse arguments[0]

    chip/string? := config.get "chip"

    return Device
        --id=id or uuid.Uuid.NIL
        --name=name or "unknown"
        --port=port
        --chip=chip or "unknown"
        --config=config

/**
The offset of the image ID in the data of an image.

An image consists of chunks that start with a word of relocation information. The
  first chunk continues with the header of the flash allocation: a marker, a
  checksum, and the ID.
*/
IMAGE-MARKER-OFFSET_ ::= system.BYTES-PER-WORD
IMAGE-ID-OFFSET_ ::= IMAGE-MARKER-OFFSET_ + 8
IMAGE-MARKER_ ::= 0xdeadface

/**
Extracts the image ID from the $data at the start of an image.
Returns null if the data doesn't look like an image.
*/
image-id_ data/ByteArray -> uuid.Uuid?:
  if data.size < IMAGE-ID-OFFSET_ + uuid.Uuid.SIZE: return null
  if (io.LITTLE-ENDIAN.uint32 data IMAGE-MARKER-OFFSET_) != IMAGE-MARKER_: return null
  // Copy the bytes, as the data might be handed over to another process.
  return uuid.Uuid (data.copy IMAGE-ID-OFFSET_ (IMAGE-ID-OFFSET_ + uuid.Uuid.SIZE))

/**
Writes the image from the $reader to the flash.

The system only knows one image for each ID. If there was a second one with the same
  ID, its space would be lost, and after a restart the system could pick the wrong
  one. Therefore, never writes an image that is already installed: if it doesn't have
  a $name, uses the installed one, otherwise replaces it.
*/
flash-image image-size/int reader/reader.Reader name/string? defines/Map --crc32/int -> uuid.Uuid:
  with-timeout --ms=120_000: flash-mutex.do:
    image := registry_.install name defines:
      logger.debug "installing container image with $image-size bytes"
      summer := crc.Crc.little-endian 32
          --polynomial=0xEDB88320
          --initial_state=0xffff_ffff
          --xor_result=0xffff_ffff
      written-size := 0
      // Read enough to know the ID.
      data/ByteArray? := reader.read
      while data and data.size < (min image-size (IMAGE-ID-OFFSET_ + uuid.Uuid.SIZE)):
        more := reader.read
        if not more: break
        data += more
      id/uuid.Uuid? := data and image-id_ data
      installed-name := id and registry_.name-of id
      use-installed := id and not name and (installed-name != null or registry_.is-bundled id)
      if use-installed: logger.debug "image is already installed"
      writer := use-installed ? null : containers.ContainerImageWriter image-size
      try:
        while written-size < image-size:
          if not data: break
          summer.add data
          // This is really subtle, but because the firmware writing crosses the RPC
          // boundary, the provided data might get neutered and handed over to another
          // process. In that case, the size after the call to writer.write is zero,
          // which isn't great for tracking progress. So we update the written size
          // before calling out to writer.write.
          written-size += data.size
          if writer:
            exception := catch:
              writer.write data
            if exception:
              throw "container image is too large for available storage ($image-size bytes)"
          if written-size < image-size: data = reader.read
        if writer and written-size < image-size:
          throw "container image is too large for available storage ($image-size bytes)"
        actual-crc32 := summer.get-as-int
        if actual-crc32 != crc32:
          logger.error "CRC32 mismatch."
          throw "CRC32 mismatch"
        if writer:
          logger.debug "installing container image with $image-size bytes -> wrote $written-size bytes"
          if installed-name: registry_.uninstall installed-name
          // Stop the one of the firmware as well. It is back after a restart if the new
          // one is uninstalled.
          else if id and registry_.is-bundled id: containers.uninstall id
          id = writer.commit --data=(name != null ? JAGUAR-INSTALLED-MAGIC : 0)
      finally:
        // If the upload was interrupted, the space in the flash must not stay
        // reserved. Has no effect after a commit.
        if writer: writer.close
      id

    return image
  unreachable

/**
Callbacks that are scheduled to run at a specific time.
This is used to kill containers that have deadlines and to restart containers with intervals.
*/
scheduled-callbacks := Schedule

// UART proxies synchronize every five seconds while they are connected. Give
// them enough time to miss two synchronizations before considering them gone.
UART-PROXY-ACTIVITY-WINDOW ::= Duration --s=15
uart-proxy-active-until-us_/int := 0

note-uart-proxy-activity --window/Duration=UART-PROXY-ACTIVITY-WINDOW -> none:
  uart-proxy-active-until-us_ =
      Time.monotonic-us + window.in-us

uart-proxy-is-active -> bool:
  return Time.monotonic-us < uart-proxy-active-until-us_

class ProxyAwareTimeout_:
  duration_/Duration
  callback_/Lambda
  token_/any? := null
  canceled_/bool := false

  constructor .duration_ --callback/Lambda:
    callback_ = callback
    schedule_

  cancel -> none:
    canceled_ = true
    if token_:
      scheduled-callbacks.remove token_
      token_ = null

  schedule_ -> none:
    token_ = scheduled-callbacks.add duration_ --callback=::
      token_ = null
      if not canceled_:
        if uart-proxy-is-active:
          schedule_
        else:
          callback_.call

/**
Schedules a container timeout.

The timeout is not scheduled when $uart-only is set and is deferred while a
  UART proxy is active.

Returns a lambda that cancels the timeout.
*/
schedule-container-timeout duration/Duration --uart-only/bool=false --callback/Lambda -> Lambda:
  if uart-only: return (::)
  timeout := ProxyAwareTimeout_ duration --callback=callback
  return (:: timeout.cancel)

/**
Starts the given image.

Does not block.
*/
start-image image/uuid.Uuid cause/string name/string? defines/Map -> none:
  wifi-disabled := (defines.get JAG-WIFI) == false

  if not wifi-disabled:
    timeout := compute-timeout defines --no-wifi-disabled
    start-image_ image cause name defines --timeout=timeout
    return

  // Run in a task, since we might need to wait for the network to be
  // disabled.
  task::
    // We wait until the HTTP server has been shut down and the network is free.
    if cause != "started":
      // In case this image was started by a network server give it time
      // to respond with an OK.
      sleep --ms=100
    wifi-manager.disable-network

    timeout := compute-timeout defines --wifi-disabled
    was-started := false
    // An uncaught exception in this task would terminate Jaguar and thus reboot
    // the device.
    catch --trace:
      was-started = start-image_ image cause name defines
          --timeout=timeout
          --on-stopped=:: | code/int |
            // If Jaguar was disabled while running the container, now is the
            // time to restart the HTTP server.
            wifi-manager.enable-network

    if not was-started:
      // Probably means that a firmware upgrade is pending, or that the system
      // couldn't start the container.
      // Either way, the 'on-stopped' above won't be called, so we enable
      // the network again here.
      wifi-manager.enable-network

/**
A map of started containers.
We have this map, so that the containers aren't garbage collected, which would
  make them stop receiving notifications (specifically, the on-stopped
  notification) from the system.
*/
started-containers_/Map ::= {:}

/**
Starts the given image, unless a firmware upgrade is pending.

Logs an error if the system can't start the image.

Returns whether the image was started or not.
*/
start-image_ -> bool
    image/uuid.Uuid
    cause/string
    name/string?
    defines/Map
    --timeout/Duration?
    --on-stopped/Lambda?=null:
  nick := name ? "container '$name'" : "program $image"
  suffix := defines.is-empty ? "" : " with $defines"

  interval := name ? (compute-interval defines) : null

  if firmware-is-upgrade-pending:
    logger.info "Not running $nick because firmware is pending upgrade"
    return false

  logger.info "$nick $cause$suffix"

  start-time := Time.monotonic-us
  // Remember the revision of the container, to detect whether a container
  // was changed while we were running.
  revision := name ? (registry_.revision name) : 0

  cancel-timeout/Lambda? := null

  schedule-next-start := ::
    if interval:
      remaining-us := interval.in-us - (Time.monotonic-us - start-time)
      scheduled-callbacks.add (Duration --us=remaining-us+1) --callback=::
        current-revision := registry_.revision name
        if current-revision == revision and registry_.contains name:
          current-entry := registry_.get-entry-by-id image
          if current-entry:
            logger.info "restarting container '$name' (interval restart)"
            start-image image "restarted" name current-entry[1]

  // Start the image, but don't wait for it to run to completion.
  container/containers.Container? := null
  exception := catch:
    container = containers.start image --on-stopped=:: | code/int |
      started-containers_.remove image
      if cancel-timeout: cancel-timeout.call

      if code == 0:
        logger.info "$nick stopped"
      else:
        logger.error "$nick stopped - exit code $code"

      if on-stopped: on-stopped.call code

      schedule-next-start.call
  if exception:
    // For example, because there isn't enough memory, or because the container was
    // built with a different SDK. Don't let that affect Jaguar or other containers.
    logger.error "$nick couldn't be started: $exception"
    schedule-next-start.call
    return false
  started-containers_[image] = container

  if timeout:
    cancel-timeout = schedule-container-timeout timeout --uart-only=uart-only_ --callback=::
      logger.error "$nick timed out after $timeout"
      container.stop

  return true

uninstall-image name/string -> none:
  with-timeout --ms=60_000: flash-mutex.do:
    if image := registry_.uninstall name:
      logger.info "container '$name' uninstalled"
    else:
      logger.error "container '$name' not found"

compute-timeout defines/Map --wifi-disabled/bool -> Duration?:
  jag-timeout := defines.get JAG-TIMEOUT
  if jag-timeout is int and jag-timeout > 0:
    return Duration --s=jag-timeout
  else if jag-timeout:
    logger.error "invalid $JAG-TIMEOUT setting ($jag-timeout)"
  return wifi-disabled ? (Duration --s=10) : null

/**
Returns the interval of the given $defines.

Containers stay installed when the device is restarted, so an interval that can't
  be parsed must not throw. The container then only runs once.
*/
compute-interval defines/Map -> Duration?:
  jag-interval := defines.get JAG-INTERVAL
  if not jag-interval: return null
  catch: return Duration.parse jag-interval
  logger.error "invalid $JAG-INTERVAL setting ($jag-interval)"
  return null

install-firmware firmware-size/int reader/reader.Reader -> none:
  with-timeout --ms=300_000: flash-mutex.do:
    logger.info "installing firmware with $firmware-size bytes"
    written-size := 0
    writer := firmware.FirmwareWriter 0 firmware-size
    try:
      last := null
      while data := reader.read:
        written-size += data.size
        writer.write data
        percent := (written-size * 100) / firmware-size
        if percent != last:
          logger.info "installing firmware with $firmware-size bytes ($percent%)"
          last = percent
      writer.commit
      logger.info "installed firmware; ready to update on chip reset"
    finally:
      writer.close
