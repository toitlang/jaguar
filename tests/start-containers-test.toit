// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

import encoding.tison
import expect show *
import system.api.containers show ContainerService
import system.api.storage show StorageService
import system.services show ServiceHandler ServiceProvider ServiceResource
import uuid show Uuid

import ..src.container-registry show JAGUAR-INSTALLED-MAGIC
import ..src.jaguar show run-installed-containers wifi-manager

ID-1 ::= Uuid.uuid5 "jaguar" "1"
ID-2 ::= Uuid.uuid5 "jaguar" "2"
ID-3 ::= Uuid.uuid5 "jaguar" "3"

main:
  service := FakeSystemService {
    // The device doesn't support fractions of hours.
    "$ID-1": ["invalid-interval", {"jag.interval": "1.5h"}],
    "$ID-2": ["no-wifi", {"jag.interval": "1.5h", "jag.wifi": false}],
    "$ID-3": ["good", {:}],
  }
  // Must be installed before the first use of the registry.
  service.install
  try:
    // The first container doesn't exist anymore.
    service.missing = ID-1
    run-installed-containers
    with-timeout --ms=5_000:
      while service.started.size < 2: sleep --ms=10
    expect-equals {ID-2, ID-3} service.started

    // The network must be available again after the container without WiFi has stopped.
    expect wifi-manager.network-is-disabled
    service.stop-all
    with-timeout --ms=5_000:
      while wifi-manager.network-is-disabled: sleep --ms=10

    // It must also be available if the container can't be started.
    service.started.clear
    service.missing = ID-2
    run-installed-containers
    sleep --ms=100
    expect-equals {ID-1, ID-3} service.started
    expect-not wifi-manager.network-is-disabled
  finally:
    // An installed service keeps the program alive.
    service.uninstall

class FakeContainer extends ServiceResource:
  id/Uuid

  constructor provider/ServiceProvider client/int .id:
    super provider client --notifiable

  on-closed -> none:

/** Provides the storage and the containers of a device. */
class FakeSystemService extends ServiceProvider implements ServiceHandler:
  entries_/Map
  missing/Uuid? := null
  started/Set ::= {}
  containers_/List := []

  constructor .entries_:
    super "test/system" --major=1 --minor=0
    // Use these services instead of the ones of the host.
    provides ContainerService.SELECTOR
        --handler=this
        --priority=ServiceProvider.PRIORITY-PREFERRED
    provides StorageService.SELECTOR
        --handler=(FakeStorageHandler entries_)
        --priority=ServiceProvider.PRIORITY-PREFERRED

  stop-all -> none:
    containers_.do: | container/FakeContainer | container.notify_ 0
    containers_ = []

  handle index/int arguments/any --gid/int --client/int -> any:
    if index == ContainerService.LIST-IMAGES-INDEX:
      result := []
      entries_.do --keys: | id/string |
        result.add-all [(Uuid.parse id).to-byte-array, null, 0, JAGUAR-INSTALLED-MAGIC]
      return result
    if index == ContainerService.LOAD-IMAGE-INDEX:
      id := Uuid arguments
      if id == missing: return null
      container := FakeContainer this client id
      containers_.add container
      return [container.serialize-for-rpc, 1]
    if index == ContainerService.START-CONTAINER-INDEX:
      started.add ((resource client arguments[0]) as FakeContainer).id
      return null
    unreachable

class FakeStorageHandler implements ServiceHandler:
  entries_/Map

  constructor .entries_:

  handle index/int arguments/any --gid/int --client/int -> any:
    if index == StorageService.BUCKET-OPEN-INDEX: return 0
    if index == StorageService.BUCKET-GET-INDEX: return tison.encode entries_
    unreachable
