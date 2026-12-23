// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

import expect show *
import io
import log
import monitor
import system.api.firmware show FirmwareService
import system.services show ServiceHandler ServiceProvider ServiceResource
import uuid show Uuid

import ..src.jaguar show Device serve-endpoint Endpoint
import ..src.uart show UartClient UartWriter

SYNC-PACKET ::= #[11, 0, 0, 1, 2, 26, 120, 54, 48, 252, 64, 122, 242, '\n']

main:
  service := FakeFirmwareService
  service.install
  try:
    test-update service
  finally:
    service.uninstall

test-update service/FakeFirmwareService:
  firmware := ByteArray 1300: it & 0xff
  size := ByteArray 4
  io.LITTLE-ENDIAN.put-uint32 size 0 firmware.size
  request := #[5, 0, 5] + size + #['\n']

  endpoint := TestEndpoint (SYNC-PACKET + request + firmware)
  device := Device --id=Uuid.NIL --name="name" --port=9000 --chip="esp32" --config={:}
  // On a device the upgrade resets the chip.
  task := task:: catch: serve-endpoint device endpoint
  try:
    with-timeout --ms=5_000: service.upgraded.get
  finally:
    task.cancel
  expect-equals firmware service.written
  expect service.committed

/** An endpoint that gets its data from a byte array instead of the UART. */
class TestEndpoint implements Endpoint:
  data_/ByteArray

  constructor .data_:

  run device/Device -> none:
    client := UartClient
        --reader=(io.Reader data_)
        --writer=FakeWriter
        --device=device
        --logger=log.default
    client.run

  name -> string: return "test"
  uses-network -> bool: return false

class FakeWriter implements UartWriter:
  write-framed data/ByteArray:

class FakeWriterResource extends ServiceResource:
  constructor provider/ServiceProvider client/int:
    super provider client

  on-closed -> none:

class FakeFirmwareService extends ServiceProvider implements ServiceHandler:
  written/ByteArray := #[]
  committed/bool := false
  upgraded/monitor.Latch ::= monitor.Latch

  constructor:
    super "test/firmware" --major=1 --minor=0
    provides FirmwareService.SELECTOR
        --handler=this
        --priority=ServiceProvider.PRIORITY-PREFERRED

  handle index/int arguments/any --gid/int --client/int -> any:
    if index == FirmwareService.IS-VALIDATION-PENDING-INDEX: return false
    if index == FirmwareService.FIRMWARE-WRITER-OPEN-INDEX:
      return FakeWriterResource this client
    if index == FirmwareService.FIRMWARE-WRITER-WRITE-INDEX:
      written += arguments[1]
      return null
    if index == FirmwareService.FIRMWARE-WRITER-FLUSH-INDEX: return 0
    if index == FirmwareService.FIRMWARE-WRITER-COMMIT-INDEX:
      committed = true
      return null
    if index == FirmwareService.UPGRADE-INDEX:
      upgraded.set true
      return null
    unreachable
