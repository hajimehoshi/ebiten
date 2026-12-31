// Copyright 2022 The Ebiten Authors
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
	"slices"
	"sync"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/hajimehoshi/ebiten/v2/internal/cocoa"
	"github.com/hajimehoshi/ebiten/v2/internal/gamepaddb"
)

// gcControllerToAdd is a controller waiting to be registered, along with the properties read from it
// when it was enumerated or its connect notification arrived.
type gcControllerToAdd struct {
	controller uintptr
	prop       controllerProperty
	rejected   bool
}

type gcHIDDeviceLookup struct {
	// rejected reports whether the controller was not registered as a gamepad.
	rejected             bool
	hidDeviceRegistryIDs []uint64
	// lookupComplete reports whether the HID device lookup needs no further retries.
	lookupComplete bool
}

type nativeGamepadsGC struct {
	// controllersToAdd and controllersToRemove hold one reference per entry, which update releases or
	// hands over to the gamepad.
	controllersToAdd    []gcControllerToAdd
	controllersToRemove []uintptr
	controllersMu       sync.Mutex

	// controllerHIDLookups maps the connected GC controllers to their HID device lookup results,
	// holding one reference per controller until disconnection.
	controllerHIDLookups map[uintptr]gcHIDDeviceLookup
}

// gcClaimState is what the GameController backend knows about a HID device GameController claims.
// When controllers disagree about a device, the greatest state applies.
type gcClaimState int

const (
	// gcClaimUndelivered means that no connected controller belongs to the device.
	gcClaimUndelivered gcClaimState = iota

	// gcClaimUnresolved means that a registered controller might belong to the device.
	gcClaimUnresolved

	// gcClaimRejected means that a rejected controller belongs to the device.
	gcClaimRejected

	// gcClaimAccepted means that a registered controller belongs to the device.
	gcClaimAccepted
)

// theGCGamepads is the running GameController backend. The notification blocks reference it
// directly, as theGamepads.native is a composite backend rather than this one.
var theGCGamepads *nativeGamepadsGC

func newNativeGamepadsGC() nativeGamepads {
	return &nativeGamepadsGC{}
}

func (g *nativeGamepadsGC) init(gamepads *gamepads) error {
	theGCGamepads = g

	initializeGCGamepads()
	return nil
}

func (g *nativeGamepadsGC) update(gamepads *gamepads) error {
	pool := cocoa.NSAutoreleasePool_new()
	defer pool.Release()

	g.controllersMu.Lock()
	defer g.controllersMu.Unlock()

	for _, c := range g.controllersToAdd {
		if _, ok := g.controllerHIDLookups[c.controller]; ok {
			objc.ID(c.controller).Send(sel_release)
			continue
		}
		if g.controllerHIDLookups == nil {
			g.controllerHIDLookups = map[uintptr]gcHIDDeviceLookup{}
		}
		// The entry takes over the reference retained by addController.
		g.controllerHIDLookups[c.controller] = gcHIDDeviceLookup{
			rejected: c.rejected,
		}
		if !c.rejected {
			objc.ID(c.controller).Send(sel_retain)
			gamepads.addGCGamepad(c.controller, c.prop)
		}
	}
	for _, controller := range g.controllersToRemove {
		if _, ok := g.controllerHIDLookups[controller]; ok {
			delete(g.controllerHIDLookups, controller)
			// Release the reference retained by addController and held by controllerHIDLookups.
			objc.ID(controller).Send(sel_release)
		}
		gamepads.removeGCGamepad(controller)
		// Release the separate reference retained by removeController for the removal queue.
		objc.ID(controller).Send(sel_release)
	}
	g.controllersToAdd = g.controllersToAdd[:0]
	g.controllersToRemove = g.controllersToRemove[:0]
	for controller, lookup := range g.controllerHIDLookups {
		if !lookup.lookupComplete {
			lookup.hidDeviceRegistryIDs, lookup.lookupComplete = gcHIDDeviceRegistryIDs(objc.ID(controller))
			g.controllerHIDLookups[controller] = lookup
		}
	}
	return nil
}

type nativeGamepadGC struct {
	controller           uintptr
	buttonMask           uint32
	hasDualshockTouchpad bool
	hasXboxPaddles       bool
	hasXboxShareButton   bool
	leftMotor            *rumbleMotor
	rightMotor           *rumbleMotor
	vibEnd               time.Time

	axes    []float64
	buttons []bool
	hats    []int
}

// close releases g's native resources. close can be called multiple times.
func (g *nativeGamepadGC) close() {
	releaseGCRumbleMotor(g.leftMotor)
	releaseGCRumbleMotor(g.rightMotor)
	g.leftMotor = nil
	g.rightMotor = nil
	if g.controller != 0 {
		objc.ID(g.controller).Send(sel_release)
		g.controller = 0
	}
}

func (g *nativeGamepadGC) update(gamepad *gamepads) error {
	// The extendedGamepad and physicalInputProfile getters return autoreleased objects, and the
	// gamepad update does not run inside an autorelease pool. The pool is safe here only because the
	// update goroutine is locked to an OS thread.
	pool := cocoa.NSAutoreleasePool_new()
	defer pool.Release()

	g.updateGCGamepad()
	if !g.vibEnd.IsZero() && time.Since(g.vibEnd) >= 0 {
		vibrateGCGamepad(g.leftMotor, g.rightMotor, 0, 0)
		g.vibEnd = time.Time{}
	}
	return nil
}

func (*nativeGamepadGC) hasOwnStandardLayoutMapping() bool {
	return false
}

func (*nativeGamepadGC) standardAxisInOwnMapping(axis gamepaddb.StandardAxis) mappingInput {
	return nil
}

func (*nativeGamepadGC) standardButtonInOwnMapping(button gamepaddb.StandardButton) mappingInput {
	return nil
}

func (g *nativeGamepadGC) axisCount() int {
	return len(g.axes)
}

func (g *nativeGamepadGC) buttonCount() int {
	return len(g.buttons)
}

func (g *nativeGamepadGC) hatCount() int {
	return len(g.hats)
}

func (g *nativeGamepadGC) isAxisReady(axis int) bool {
	return axis >= 0 && axis < g.axisCount()
}

func (g *nativeGamepadGC) axisValue(axis int) float64 {
	if axis < 0 || axis >= len(g.axes) {
		return 0
	}
	return g.axes[axis]
}

func (g *nativeGamepadGC) isButtonPressed(button int) bool {
	if button < 0 || button >= len(g.buttons) {
		return false
	}
	return g.buttons[button]
}

func (g *nativeGamepadGC) buttonValue(button int) float64 {
	if g.isButtonPressed(button) {
		return 1
	}
	return 0
}

func (g *nativeGamepadGC) hatState(hat int) int {
	if hat < 0 || hat >= len(g.hats) {
		return 0
	}
	return g.hats[hat]
}

func (g *nativeGamepadGC) vibrate(duration time.Duration, strongMagnitude float64, weakMagnitude float64) {
	if strongMagnitude <= 0 && weakMagnitude <= 0 {
		g.vibEnd = time.Time{}
		vibrateGCGamepad(g.leftMotor, g.rightMotor, 0, 0)
		return
	}
	g.vibEnd = time.Now().Add(duration)
	vibrateGCGamepad(g.leftMotor, g.rightMotor, strongMagnitude, weakMagnitude)
}

// hidDeviceClaimState returns the state of the HID device with the given registry ID, which is zero if
// unavailable.
func (g *nativeGamepadsGC) hidDeviceClaimState(id uint64) gcClaimState {
	if id == 0 {
		return gcClaimUnresolved
	}
	state := gcClaimUndelivered
	for _, lookup := range g.controllerHIDLookups {
		switch {
		case slices.Contains(lookup.hidDeviceRegistryIDs, id):
			if lookup.rejected {
				state = max(state, gcClaimRejected)
			} else {
				state = max(state, gcClaimAccepted)
			}
		case !lookup.rejected && len(lookup.hidDeviceRegistryIDs) == 0:
			// The controller's devices are unknown, so it might belong to any device. Reporting the
			// device as undelivered could list the same controller twice.
			state = max(state, gcClaimUnresolved)
		}
	}
	return state
}
