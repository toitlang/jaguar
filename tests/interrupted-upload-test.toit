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
  // Must be installed before the first use of the registry.
  service.install
  try:
    // The connection was closed.
    expect-throw "INTERRUPTED": flash-image IMAGE.size InterruptedReader null {:} --crc32=(crc32 IMAGE)
    expect-equals 1 service.opened
    expect-equals 0 service.reserved

    expect-throw "CRC32 mismatch": flash-image IMAGE.size (io.Reader IMAGE) null {:} --crc32=1234
    expect-equals 0 service.reserved

    id := flash-image IMAGE.size (io.Reader IMAGE.copy) null {:} --crc32=(crc32 IMAGE)
    expect-equals Uuid.NIL id
    expect-equals 3 service.opened
    expect-equals 0 service.reserved
  finally:
    // An installed service keeps the program alive.
    service.uninstall

/** A reader that fails after the first part of the image. */
class InterruptedReader extends io.Reader:
  is-first_/bool := true

  read_ -> ByteArray?:
    if not is-first_: throw "INTERRUPTED"
    is-first_ = false
    return IMAGE[..1000].copy

class FakeWriter extends ServiceResource:
  service_/FakeSystemService

  constructor .service_ client/int:
    super service_ client
    service_.opened++
    service_.reserved++

  on-closed -> none:
    service_.reserved--

/** Provides the storage and the containers of a device. */
class FakeSystemService extends ServiceProvider implements ServiceHandler:
  opened/int := 0
  reserved/int := 0

  constructor:
    super "test/system" --major=1 --minor=0
    // Use these services instead of the ones of the host.
    provides ContainerService.SELECTOR
        --handler=this
        --priority=ServiceProvider.PRIORITY-PREFERRED
    provides StorageService.SELECTOR
        --handler=FakeStorageHandler
        --priority=ServiceProvider.PRIORITY-PREFERRED

  handle index/int arguments/any --gid/int --client/int -> any:
    if index == ContainerService.LIST-IMAGES-INDEX: return []
    if index == ContainerService.IMAGE-WRITER-OPEN-INDEX: return FakeWriter this client
    if index == ContainerService.IMAGE-WRITER-WRITE-INDEX: return null
    if index == ContainerService.IMAGE-WRITER-COMMIT-INDEX:
      // Like the real service, closes the writer.
      ((resource client arguments[0]) as FakeWriter).close
      return Uuid.NIL.to-byte-array
    unreachable

class FakeStorageHandler implements ServiceHandler:
  handle index/int arguments/any --gid/int --client/int -> any:
    if index == StorageService.BUCKET-OPEN-INDEX: return 0
    if index == StorageService.BUCKET-GET-INDEX: return tison.encode {:}
    unreachable
