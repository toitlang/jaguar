// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

import crypto.crc show crc32
import encoding.tison
import expect show *
import io
import system
import system.api.containers show ContainerService
import system.api.storage show StorageService
import system.services show ServiceHandler ServiceProvider ServiceResource
import uuid show Uuid

import ..src.jaguar show flash-image registry_

/**
Tests that there is never more than one image with the same ID in the flash.

The system can't free the space of the other ones. After a restart it could also use
  the image of 'jag run' instead of the installed one, which was then lost.
*/
main:
  service := FakeSystemService
  // Must be installed before the first use of the registry.
  service.install
  try:
    id := Uuid.uuid5 "test" "app"
    other-id := Uuid.uuid5 "test" "other"

    expect-equals id (flash id "app")
    expect-equals [id] service.images

    // Running the same program uses the installed image.
    2.repeat: expect-equals id (flash id null)
    expect-equals [id] service.images
    expect (registry_.contains "app")
    // The content is still checked.
    expect-throw "CRC32 mismatch": flash id null --crc32=1234
    expect-equals [id] service.images

    // Other programs are written.
    expect-equals other-id (flash other-id null)
    expect-equals [id, other-id] service.images

    // Installing it with a different name replaces the image.
    expect-equals id (flash id "new-name")
    expect-equals [id] service.images
    expect-not (registry_.contains "app")
    expect (registry_.contains "new-name")

    test-bundled service id
  finally:
    // An installed service keeps the program alive.
    service.uninstall

/**
Tests that Jaguar leaves the containers alone that are part of the firmware.

They could, for example, provide the network.
*/
test-bundled service/FakeSystemService installed-id/Uuid:
  bundled-id := Uuid.uuid5 "test" "bundled"
  service.images.add bundled-id
  service.bundled[bundled-id] = "driver"
  first-id := Uuid.uuid5 "test" "first"
  second-id := Uuid.uuid5 "test" "second"

  // The program of the previous 'jag run' is removed, but not the bundled one.
  expect-equals first-id (flash first-id null)
  expect-equals second-id (flash second-id null)
  expect-equals [installed-id, bundled-id, second-id] service.images

  // Running the same program doesn't write a second image with the same ID.
  expect-equals bundled-id (flash bundled-id null)
  expect-equals [installed-id, bundled-id] service.images

  // Installing it replaces the bundled image. Otherwise, it would run twice.
  expect-equals bundled-id (flash bundled-id "driver")
  expect-equals [installed-id, bundled-id] service.images

flash id/Uuid name/string? --crc32/int?=null -> Uuid:
  image := create-image id
  return flash-image image.size (SmallReader image) name {:} --crc32=(crc32 or (checksum image))

checksum image/ByteArray -> int: return crc32 image

/** Creates the data of an image as the 'snapshot-to-image' tool does. */
create-image id/Uuid -> ByteArray:
  result := ByteArray 3000: it & 0xff
  io.LITTLE-ENDIAN.put-uint32 result system.BYTES-PER-WORD 0xdeadface
  result.replace (system.BYTES-PER-WORD + 8) id.to-byte-array
  return result

/** A reader for which the image ID isn't part of the first chunk. */
class SmallReader extends io.Reader:
  data_/ByteArray
  position_/int := 0

  constructor .data_:

  read_ -> ByteArray?:
    if position_ == data_.size: return null
    from := position_
    position_ = min data_.size (from + 10)
    return data_[from..position_].copy

class FakeWriter extends ServiceResource:
  written/ByteArray := #[]

  constructor service/ServiceProvider client/int:
    super service client

  on-closed -> none:

/** Provides the storage and the containers of a device. */
class FakeSystemService extends ServiceProvider implements ServiceHandler:
  /** The IDs of all images in the flash. Can contain duplicates. */
  images/List := []
  /** The names of the containers that are part of the firmware. */
  bundled/Map := {:}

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
    if index == ContainerService.LIST-IMAGES-INDEX:
      result := []
      images.do: result.add-all [it.to-byte-array, bundled.get it, 0, 0]
      return result
    if index == ContainerService.UNINSTALL-IMAGE-INDEX:
      images.remove (Uuid arguments)
      return null
    if index == ContainerService.IMAGE-WRITER-OPEN-INDEX:
      return FakeWriter this client
    if index == ContainerService.IMAGE-WRITER-WRITE-INDEX:
      ((resource client arguments[0]) as FakeWriter).written += arguments[1]
      return null
    if index == ContainerService.IMAGE-WRITER-COMMIT-INDEX:
      writer := (resource client arguments[0]) as FakeWriter
      offset := system.BYTES-PER-WORD + 8
      id := Uuid writer.written[offset..offset + Uuid.SIZE]
      images.add id
      // Like the real service, closes the writer.
      writer.close
      return id.to-byte-array
    unreachable

class FakeStorageHandler implements ServiceHandler:
  handle index/int arguments/any --gid/int --client/int -> any:
    if index == StorageService.BUCKET-OPEN-INDEX: return 0
    if index == StorageService.BUCKET-GET-INDEX: return tison.encode {:}
    if index == StorageService.BUCKET-SET-INDEX: return null
    unreachable
