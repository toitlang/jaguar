// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

import expect show *
import io
import log
import net
import net.tcp
import net.udp
import uuid show Uuid

import ..src.jaguar show Device
import ..src.network show EndpointHttp

main:
  test-temporary-failure
  test-permanent-failure

test-temporary-failure:
  // The first and the third broadcast fail.
  network := FakeNetwork --stop-after=5:: it == 1 or it == 3
  broadcast network
  expect-equals 5 network.attempts

test-permanent-failure:
  network := FakeNetwork --stop-after=1000:: it > 2
  // The endpoint must be able to start again with a new network.
  expect-throw "SEND FAILED": broadcast network
  expect network.attempts < 100

broadcast network/net.Interface:
  device := Device --id=Uuid.NIL --name="name" --port=9000 --chip="esp32" --config={:}
  endpoint := EndpointHttp log.default
  endpoint.broadcast-identity network device "http://localhost:9000"

/** A network where sending datagrams can fail. */
class FakeNetwork implements net.Interface udp.Socket:
  attempts/int := 0
  stop-after_/int
  should-fail_/Lambda

  constructor --stop-after/int should-fail/Lambda:
    stop-after_ = stop-after
    should-fail_ = should-fail

  is-closed -> bool: return attempts >= stop-after_
  udp-open --port/int?=null -> udp.Socket: return this

  send datagram/udp.Datagram -> none:
    attempts++
    if should-fail_.call attempts: throw "SEND FAILED"

  broadcast -> bool: return true
  broadcast= value/bool:
  close -> none:

  name -> string: return "fake"
  address -> net.IpAddress: unreachable
  resolve host/string -> List: unreachable
  tcp-connect host/string port/int -> tcp.Socket: unreachable
  tcp-connect address/net.SocketAddress -> tcp.Socket: unreachable
  tcp-listen port/int -> tcp.ServerSocket: unreachable
  on-closed lambda/Lambda? -> none: unreachable
  local-address -> net.SocketAddress: unreachable
  receive -> udp.Datagram: unreachable
  connect address/net.SocketAddress -> none: unreachable
  read -> ByteArray?: unreachable
  write data/io.Data from/int=0 to/int=data.byte-size -> int: unreachable
  mtu -> int: unreachable
