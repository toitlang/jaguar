// Copyright (C) 2026 Toit contributors.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

import expect show *

import ..src.schedule

main:
  test-remove
  test-random
  test-callbacks

test-remove:
  queue := PriorityQueue_
  elements := [0, 4, 1, 5, 6, 3, 2].map: PriorityQueueElement_ it --priority=it
  elements.do: queue.add it
  // Replaces the removed 5 with the 2, which is smaller than its
  // new parent.
  queue.remove elements[3]
  expect-equals [0, 1, 2, 3, 4, 6] (drain queue)

test-random:
  set-random-seed "schedule-test"
  200.repeat:
    queue := PriorityQueue_
    elements := List 30: PriorityQueueElement_ it --priority=(random 100)
    elements.do: queue.add it
    15.repeat:
      index := random elements.size
      queue.remove elements[index]
      elements.remove --at=index
    priorities := elements.map: it.priority
    priorities.sort --in-place
    expect-equals priorities (drain queue)

drain queue/PriorityQueue_ -> List:
  result := []
  while queue.size > 0: result.add queue.remove-first.priority
  return result

test-callbacks:
  schedule := Schedule
  called := []
  tokens := [5, 40, 10, 200, 210, 30, 20].map: | ms |
    schedule.add (Duration --ms=ms) --callback=:: called.add ms
  schedule.remove tokens[3]
  // Removing a token again doesn't have any effect.
  schedule.remove tokens[3]
  sleep --ms=120
  expect-equals [5, 10, 20, 30, 40] called
  sleep --ms=200
  expect-equals [5, 10, 20, 30, 40, 210] called
