// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

import encoding.tison
import expect show *
import system.api.containers show ContainerService
import system.api.storage show StorageService
import system.containers
import system.services show ServiceHandler ServiceProvider
import uuid show Uuid

import ..src.container-registry show ContainerRegistry JAGUAR-INSTALLED-MAGIC

APP ::= Uuid.uuid5 "test" "app"

/** Tests that Jaguar can't uninstall or replace itself. */
main:
  service := FakeSystemService
  // Must be installed before the first use of the registry.
  service.install
  try:
    registry := ContainerRegistry
    expect-throw "'jaguar' is Jaguar itself": registry.uninstall "jaguar"
    expect-throw "'jaguar' is Jaguar itself": registry.install "jaguar" {:}: unreachable
    expect-equals [] service.uninstalled
    expect (registry.contains "jaguar")

    expect-equals APP (registry.uninstall "app")
    expect-equals [APP] service.uninstalled
  finally:
    // An installed service keeps the program alive.
    service.uninstall

/** Provides the storage and the containers of a device with Jaguar and an app. */
class FakeSystemService extends ServiceProvider implements ServiceHandler:
  uninstalled/List ::= []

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
      return [
        containers.current.to-byte-array, "jaguar", 0, 0,
        APP.to-byte-array, null, 0, JAGUAR-INSTALLED-MAGIC,
      ]
    if index == ContainerService.UNINSTALL-IMAGE-INDEX:
      uninstalled.add (Uuid arguments)
      return null
    unreachable

class FakeStorageHandler implements ServiceHandler:
  handle index/int arguments/any --gid/int --client/int -> any:
    if index == StorageService.BUCKET-OPEN-INDEX: return 0
    if index == StorageService.BUCKET-GET-INDEX: return tison.encode {"$APP": ["app", {:}]}
    if index == StorageService.BUCKET-SET-INDEX: return null
    unreachable
