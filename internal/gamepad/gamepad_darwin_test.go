// Copyright 2026 The Ebitengine Authors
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

package gamepad_test

import (
	"testing"
	"time"

	"github.com/hajimehoshi/ebiten/v2/internal/gamepad"
)

const (
	claimedDeviceID = 1
	otherDeviceID   = 2
)

// Issue #4157
func TestIOKitTakesOverUndeliveredDevice(t *testing.T) {
	now := time.Now()
	d := gamepad.NewClaimedHIDDeviceForTest(claimedDeviceID, now)
	if got, want := d.Update(now), false; got != want {
		t.Errorf("just after the connection: got: %t, want: %t", got, want)
	}

	d.SetController(otherDeviceID)
	now = now.Add(5 * time.Second)
	if got, want := d.Update(now), true; got != want {
		t.Errorf("without a controller for the device: got: %t, want: %t", got, want)
	}

	d.SetController(claimedDeviceID)
	if got, want := d.Update(now), false; got != want {
		t.Errorf("after a late controller: got: %t, want: %t", got, want)
	}

	now = now.Add(5 * time.Second)
	if got, want := d.Update(now), false; got != want {
		t.Errorf("while the controller is connected: got: %t, want: %t", got, want)
	}

	d.RemoveController()
	if got, want := d.Update(now), false; got != want {
		t.Errorf("just after the controller's disconnection: got: %t, want: %t", got, want)
	}

	now = now.Add(5 * time.Second)
	if got, want := d.Update(now), true; got != want {
		t.Errorf("long after the controller's disconnection: got: %t, want: %t", got, want)
	}
}

func TestIOKitLeavesDeviceToUnknownController(t *testing.T) {
	now := time.Now()
	d := gamepad.NewClaimedHIDDeviceForTest(claimedDeviceID, now)
	d.SetController()
	if got, want := d.Update(now.Add(5*time.Second)), false; got != want {
		t.Errorf("got: %t, want: %t", got, want)
	}
}
