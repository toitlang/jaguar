// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

import crypto.crc show crc32
import encoding.tison
import expect show *
import io
import system.api.containers show ContainerService
import system.api.storage show StorageService
import system.services show ServiceHandler ServiceProvider ServiceResource
import uuid show Uuid

import ..src.jaguar show flash-image

IMAGE ::= ByteArray 3000: it & 0xff

main:
  service := FakeSystemService
  service.install
  try:
    expect-throw "container image is too large for available storage (3000 bytes)":
      flash-image IMAGE.size (io.Reader IMAGE) null {:} --crc32=(crc32 IMAGE)
    expect-equals 0 service.reserved
  finally:
    service.uninstall

class FakeWriter extends ServiceResource:
  service_/FakeSystemService
  written/ByteArray := #[]

  constructor .service_ client/int:
    super service_ client
    service_.opened++
    service_.reserved++

  on-closed -> none:
    service_.reserved--

class FakeSystemService extends ServiceProvider implements ServiceHandler:
  opened/int := 0
  reserved/int := 0

  constructor:
    super "test/system" --major=1 --minor=0
    provides ContainerService.SELECTOR
        --handler=this
        --priority=ServiceProvider.PRIORITY-PREFERRED
    provides StorageService.SELECTOR
        --handler=FakeStorageHandler
        --priority=ServiceProvider.PRIORITY-PREFERRED

  handle index/int arguments/any --gid/int --client/int -> any:
    if index == ContainerService.LIST-IMAGES-INDEX: return []
    if index == ContainerService.IMAGE-WRITER-OPEN-INDEX: return FakeWriter this client
    if index == ContainerService.IMAGE-WRITER-WRITE-INDEX:
      writer := (resource client arguments[0]) as FakeWriter
      chunk := arguments[1] as ByteArray
      if writer.written.size + chunk.size > 1000:
        throw "flash write failed"
      writer.written += chunk
      return null
    if index == ContainerService.IMAGE-WRITER-COMMIT-INDEX:
      ((resource client arguments[0]) as FakeWriter).close
      return Uuid.NIL.to-byte-array
    unreachable

class FakeStorageHandler implements ServiceHandler:
  handle index/int arguments/any --gid/int --client/int -> any:
    if index == StorageService.BUCKET-OPEN-INDEX: return 0
    if index == StorageService.BUCKET-GET-INDEX: return tison.encode {:}
    unreachable