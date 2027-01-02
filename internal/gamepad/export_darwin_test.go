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

package gamepad

import (
	"time"
)

// ClaimedHIDDeviceForTest is a HID device claimed by GameController.
type ClaimedHIDDeviceForTest struct {
	gc      nativeGamepadsGC
	claimed claimedHIDDevice
}

// NewClaimedHIDDeviceForTest returns a device connected at now.
func NewClaimedHIDDeviceForTest(registryID uint64, now time.Time) *ClaimedHIDDeviceForTest {
	return &ClaimedHIDDeviceForTest{
		claimed: claimedHIDDevice{
			registryID: registryID,
			deadline:   now.Add(gcDeliveryTimeout),
		},
	}
}

// SetController makes a controller with the given HID device registry IDs the only connected one.
func (d *ClaimedHIDDeviceForTest) SetController(registryIDs ...uint64) {
	d.gc.controllerHIDLookups = map[uintptr]gcHIDDeviceLookup{
		1: {
			hidDeviceRegistryIDs: registryIDs,
		},
	}
}

// RemoveController disconnects the controller.
func (d *ClaimedHIDDeviceForTest) RemoveController() {
	d.gc.controllerHIDLookups = nil
}

// Update updates the device and reports whether the IOKit backend provides it.
func (d *ClaimedHIDDeviceForTest) Update(now time.Time) bool {
	d.claimed.update(d.gc.hidDeviceClaimState(d.claimed.registryID), now)
	return d.claimed.takenOver
}
