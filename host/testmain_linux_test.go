// Copyright 2026 Cloudfra
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

//go:build linux

package host

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

// mountQueueParallelSlots is how many tests the test runner may hold in
// parallel at once in this package. Every mount test queued behind a volume
// another test holds takes a parallel slot while it waits, and the test holding
// the volume gives it back only when the suite it is running is over, which for
// the driver conformance suite is a tree of parallel subtests needing slots of
// their own. The runner's own default is one slot per CPU, fewer than the mount
// tests this package queues at once, so that default leaves the test holding the
// volume waiting for a slot while every slot is held by a test waiting for the
// volume: nothing can move, and the binary stops only at its timeout.
const mountQueueParallelSlots = 64

// TestMain gives the runner the slots the volume queue needs, and leaves a
// -parallel named on the command line exactly as it was given.
func TestMain(m *testing.M) {
	if parallelSlotsHoldDefault() {
		if err := flag.Set("test.parallel", strconv.Itoa(mountQueueParallelSlots)); err != nil {
			fmt.Fprintf(os.Stderr, "host: TestMain: test.parallel: %v\n", err)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

// parallelSlotsHoldDefault reports whether the runner still holds the default
// slot count, which is the one the volume queue deadlocks against.
// [testing.M.Run] parses the test flags itself, so the command line is read here
// rather than through flag.Visit.
func parallelSlotsHoldDefault() bool {
	for _, arg := range os.Args[1:] {
		name, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if name == "parallel" || name == "test.parallel" {
			return false
		}
	}
	slots, err := strconv.Atoi(flag.Lookup("test.parallel").Value.String())
	return err == nil && slots < mountQueueParallelSlots
}
