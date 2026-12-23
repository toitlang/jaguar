// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

import expect show *
import io
import log
import uuid

import ..src.jaguar
import ..src.uart

class FakeWriter implements UartWriter:
  packets/List ::= []

  write-framed data/ByteArray:
    packets.add data

SYNC-PACKET ::= #[11, 0, 0, 1, 2, 26, 120, 54, 48, 252, 64, 122, 242, '\n']
WRONG-MAGIC ::= #[11, 0, 0, 1, 2, 26, 120, 54, 48, 252, 64, 122, 243, '\n']
WRONG-COMMAND ::= #[11, 0, 1, 1, 2, 26, 120, 54, 48, 252, 64, 122, 242, '\n']

main:
  test-sync #[]
  test-sync "short\n".to-byte-array
  test-sync "a longer line than a sync packet\n".to-byte-array
  // A line that has the same length as a sync packet.
  test-sync "thirteen char\n".to-byte-array
  test-sync WRONG-MAGIC
  test-sync WRONG-COMMAND

/** Tests that the client skips the $garbage and stops at the sync packet. */
test-sync garbage/ByteArray:
  reader := io.Reader garbage + SYNC-PACKET + #[1, 2, 3]
  device := Device --id=uuid.Uuid.NIL --name="name" --port=9000 --chip="esp32" --config={:}
  client := UartClient
      --reader=reader
      --writer=FakeWriter
      --device=device
      --logger=log.default
  with-timeout --ms=2_000: client.sync
  expect-equals (SYNC-PACKET + #[1, 2, 3]) reader.read-all
