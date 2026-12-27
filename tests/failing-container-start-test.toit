// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

import encoding.tison
import expect show *
import system.api.containers show ContainerService
import system.api.storage show StorageService
import system.services show ServiceHandler ServiceProvider ServiceResource
import uuid show Uuid

import ..src.jaguar show JAG-INTERVAL JAG-WIFI run-installed-containers wifi-manager
import ..src.container-registry show JAGUAR-INSTALLED-MAGIC

GOOD-1 ::= Uuid.uuid5 "test" "good-1"
BAD ::= Uuid.uuid5 "test" "bad"
BAD-WITHOUT-WIFI ::= Uuid.uuid5 "test" "bad-without-wifi"
BAD-ONCE ::= Uuid.uuid5 "test" "bad-once"
GOOD-2 ::= Uuid.uuid5 "test" "good-2"

/**
Tests that containers that can't be started affect neither Jaguar nor the
  other containers.
*/
main:
  service := FakeSystemService
  // Must be installed before the first use of the registry.
  service.install
  try:
    run-installed-containers
    expect-equals [GOOD-1, GOOD-2] service.started

    // The container without Wi-Fi is started in a task. An exception there would
    // end Jaguar, and thus restart the device.
    with-timeout --ms=5_000:
      while not service.failed.contains BAD-WITHOUT-WIFI: sleep --ms=10
    sleep --ms=50
    // Jaguar can be reached again.
    expect-not wifi-manager.network-is-disabled

    // Containers with an interval get another chance.
    with-timeout --ms=5_000:
      while not service.started.contains BAD-ONCE: sleep --ms=10
    expect-equals [GOOD-1, GOOD-2, BAD-ONCE] service.started
    expect-equals [BAD, BAD-ONCE, BAD-WITHOUT-WIFI] service.failed
  finally:
    // An installed service keeps the program alive.
    service.uninstall

class FakeContainer extends ServiceResource:
  id/Uuid

  constructor service/ServiceProvider client/int .id:
    super service client

  on-closed -> none:

/** Provides the storage and the containers of a device. */
class FakeSystemService extends ServiceProvider implements ServiceHandler:
  started/List := []
  failed/List := []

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
      [GOOD-1, BAD, BAD-WITHOUT-WIFI, BAD-ONCE, GOOD-2].do:
        result.add-all [it.to-byte-array, null, 0, JAGUAR-INSTALLED-MAGIC]
      return result
    if index == ContainerService.LOAD-IMAGE-INDEX:
      return [(FakeContainer this client (Uuid arguments)).serialize-for-rpc, 100]
    if index == ContainerService.START-CONTAINER-INDEX:
      id := ((resource client arguments[0]) as FakeContainer).id
      if id == BAD or id == BAD-WITHOUT-WIFI or (id == BAD-ONCE and not failed.contains id):
        failed.add id
        throw "OUT_OF_MEMORY"
      started.add id
      return null
    unreachable

class FakeStorageHandler implements ServiceHandler:
  handle index/int arguments/any --gid/int --client/int -> any:
    if index == StorageService.BUCKET-OPEN-INDEX: return 0
    if index == StorageService.BUCKET-GET-INDEX:
      return tison.encode {
        "$BAD-WITHOUT-WIFI": ["bad-without-wifi", { JAG-WIFI: false }],
        "$BAD-ONCE": ["bad-once", { JAG-INTERVAL: "200ms" }],
      }
    unreachable
