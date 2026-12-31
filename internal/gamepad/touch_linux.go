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

//go:build !android && !nintendosdk && !playstation5

package gamepad

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/hajimehoshi/ebiten/v2/internal/mathutil"
)

// evdevKind is what an event node is, decided from its capabilities and properties.
type evdevKind int

const (
	// evdevKindOther is a node that is neither: a keyboard, a mouse, a tablet, or the motion sensors
	// of a controller, which the kernel registers as an accelerometer device of its own.
	evdevKindOther evdevKind = iota

	// evdevKindGamepad is a node with absolute axes that is polled for buttons, axes, and hats.
	evdevKindGamepad

	// evdevKindTouchSurface is a multitouch device without gamepad buttons, like the touchpad of a
	// controller, which the kernel registers as a node of its own next to the gamepad node. Such a
	// node is used only as the touch surface of an open gamepad of the same controller.
	evdevKindTouchSurface
)

// classifyEvdev decides what an event node is from its event, key, and absolute axis bits. The
// property bits tell a gamepad from the motion sensors of a controller, so props, which reads them,
// is called only for a node that could be a gamepad, and its error is returned.
func classifyEvdev(evBits, keyBits, absBits []byte, props func() ([]byte, error)) (evdevKind, error) {
	if !isBitSet(evBits, unix.EV_ABS) {
		return evdevKindOther, nil
	}
	if isBitSet(absBits, _ABS_MT_SLOT) && isBitSet(absBits, _ABS_MT_POSITION_X) &&
		isBitSet(absBits, _ABS_MT_POSITION_Y) && isBitSet(absBits, _ABS_MT_TRACKING_ID) {
		if !hasGamepadButton(keyBits) {
			return evdevKindTouchSurface, nil
		}
	}
	// Tablets, touchscreens, touchpads, and the absolute mice of virtual machines have absolute axes
	// too, and so do keyboards with a volume axis (#2039). The buttons of a large tablet pad run into
	// the gamepad buttons, so the pen is checked first.
	if hasPen(keyBits) || !hasGamepadAxis(absBits) || (!hasGamepadButton(keyBits) && hasPointerButton(keyBits)) {
		return evdevKindOther, nil
	}
	propBits, err := props()
	if err != nil {
		return evdevKindOther, err
	}
	if isBitSet(propBits, _INPUT_PROP_ACCELEROMETER) {
		return evdevKindOther, nil
	}
	return evdevKindGamepad, nil
}

func isAnyBitSet(s []byte, first, last int) bool {
	for bit := first; bit <= last; bit++ {
		if isBitSet(s, bit) {
			return true
		}
	}
	return false
}

// hasGamepadButton reports whether the key bits have a button of a joystick or a gamepad.
func hasGamepadButton(keyBits []byte) bool {
	return isAnyBitSet(keyBits, _BTN_JOYSTICK, _BTN_DIGI-1) ||
		isAnyBitSet(keyBits, _BTN_DPAD_UP, _BTN_DPAD_RIGHT) ||
		isAnyBitSet(keyBits, _BTN_TRIGGER_HAPPY1, _BTN_TRIGGER_HAPPY40)
}

// hasPen reports whether the key bits have the pen or the stylus button of a tablet.
func hasPen(keyBits []byte) bool {
	return isBitSet(keyBits, _BTN_TOOL_PEN) || isBitSet(keyBits, _BTN_STYLUS)
}

// hasPointerButton reports whether the key bits have a mouse button or a digitizer code.
func hasPointerButton(keyBits []byte) bool {
	if isAnyBitSet(keyBits, _BTN_DIGI, _BTN_WHEEL-1) {
		return true
	}
	// The generic buttons of a controller with more than 16 of them run into the mouse buttons.
	return !isBitSet(keyBits, _BTN_MOUSE-1) && isAnyBitSet(keyBits, _BTN_MOUSE, _BTN_JOYSTICK-1)
}

// hasGamepadAxis reports whether the absolute axis bits have an axis or a hat of a joystick or a
// gamepad.
func hasGamepadAxis(absBits []byte) bool {
	return isAnyBitSet(absBits, _ABS_X, _ABS_BRAKE) ||
		isAnyBitSet(absBits, _ABS_HAT0X, _ABS_HAT3Y)
}

// maxTouchSlots bounds the slots read from a touch surface node, whatever it reports.
const maxTouchSlots = 16

// touchNode is the opened touch surface node of a controller. The kernel delivers its contacts
// with the multitouch protocol: a slot event selects the slot the following events apply to, a
// tracking id of -1 ends a contact and any other value identifies one, and each contact's
// position arrives as its own events.
type touchNode struct {
	path    string
	fdPlus1 int

	xInfo, yInfo input_absinfo
	slots        []touchContact
	current      int
	dropped      bool
}

// newTouchNode reads the slot layout and the current contacts of an opened touch surface node.
func newTouchNode(fd int, path string) (*touchNode, error) {
	t := &touchNode{
		path:    path,
		fdPlus1: fd + 1,
	}
	var slotInfo input_absinfo
	if err := ioctl(fd, uint(_EVIOCGABS(_ABS_MT_SLOT)), unsafe.Pointer(&slotInfo)); err != nil {
		return nil, fmt.Errorf("gamepad: ioctl for the slot abs failed: %w", err)
	}
	if err := ioctl(fd, uint(_EVIOCGABS(_ABS_MT_POSITION_X)), unsafe.Pointer(&t.xInfo)); err != nil {
		return nil, fmt.Errorf("gamepad: ioctl for the touch x abs failed: %w", err)
	}
	if err := ioctl(fd, uint(_EVIOCGABS(_ABS_MT_POSITION_Y)), unsafe.Pointer(&t.yInfo)); err != nil {
		return nil, fmt.Errorf("gamepad: ioctl for the touch y abs failed: %w", err)
	}
	slotCount := int(slotInfo.maximum) + 1
	if slotCount < 1 {
		return nil, fmt.Errorf("gamepad: touch surface has no slots")
	}
	t.slots = make([]touchContact, min(slotCount, maxTouchSlots))
	if err := t.pollSlots(); err != nil {
		return nil, err
	}
	return t, nil
}

func (t *touchNode) close() {
	if t.fdPlus1 == 0 {
		return
	}
	_ = unix.Close(t.fdPlus1 - 1)
	t.fdPlus1 = 0
}

// pollSlots replaces the contacts, and the selected slot, with the node's current state.
//
// The selected slot has to be read back along with the contacts: a slot event is sent only when the
// slot changes, so the slot selected before a dropped sync is never repeated, and applying the
// events that follow to the slot selected before the drop would put them on the wrong contact.
func (t *touchNode) pollSlots() error {
	fd := t.fdPlus1 - 1

	var slotInfo input_absinfo
	if err := ioctl(fd, uint(_EVIOCGABS(_ABS_MT_SLOT)), unsafe.Pointer(&slotInfo)); err != nil {
		return fmt.Errorf("gamepad: ioctl for the slot abs failed: %w", err)
	}
	t.current = int(slotInfo.value)

	// struct input_mt_request_layout { __u32 code; __s32 values[num_slots]; }
	buf := make([]int32, 1+len(t.slots))
	size := uint(len(buf)) * uint(unsafe.Sizeof(buf[0]))
	for _, code := range []int{_ABS_MT_TRACKING_ID, _ABS_MT_POSITION_X, _ABS_MT_POSITION_Y} {
		buf[0] = int32(code)
		if err := ioctl(fd, _EVIOCGMTSLOTS(size), unsafe.Pointer(&buf[0])); err != nil {
			return fmt.Errorf("gamepad: ioctl for the touch slots failed: %w", err)
		}
		for slot, value := range buf[1:] {
			t.handleSlotValue(slot, code, value)
		}
	}
	return nil
}

// update applies the node's pending events to its contacts.
func (t *touchNode) update() error {
	for {
		e, ok, err := readInputEvent(t.fdPlus1 - 1)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}

		if e.typ == unix.EV_SYN && e.code == _SYN_DROPPED {
			t.dropped = true
		}
		if t.dropped {
			// Ignore events through the next SYN_REPORT, then restore the slot state.
			if e.typ == unix.EV_SYN && e.code == _SYN_REPORT {
				if err := t.pollSlots(); err != nil {
					return err
				}
				t.dropped = false
			}
			continue
		}

		if e.typ == unix.EV_ABS {
			t.handleAbsEvent(int(e.code), e.value)
		}
	}
}

// handleAbsEvent applies one absolute axis event: a slot event selects the current slot, and the
// other multitouch events update it. Events for a slot the node did not report are ignored.
func (t *touchNode) handleAbsEvent(code int, value int32) {
	if code == _ABS_MT_SLOT {
		t.current = int(value)
		return
	}
	if t.current < 0 || t.current >= len(t.slots) {
		return
	}
	t.handleSlotValue(t.current, code, value)
}

func (t *touchNode) handleSlotValue(slot, code int, value int32) {
	c := &t.slots[slot]
	switch code {
	case _ABS_MT_TRACKING_ID:
		c.active = value >= 0
		c.id = int(value)
	case _ABS_MT_POSITION_X:
		c.x = normalizeAbs(value, t.xInfo)
	case _ABS_MT_POSITION_Y:
		// The kernel's y grows downward, as the touch API's does.
		c.y = normalizeAbs(value, t.yInfo)
	}
}

// normalizeAbs maps an absolute axis value to 0..1 over the axis's range, clamping a value past
// either end so that a device reporting outside the range it declared cannot leave the range the
// touch API documents. An axis with an empty range has no position to report, so its value is 0.
func normalizeAbs(value int32, info input_absinfo) float64 {
	r := float64(info.maximum) - float64(info.minimum)
	if r <= 0 {
		return 0
	}
	return mathutil.Clamp01((float64(value) - float64(info.minimum)) / r)
}

func (g *nativeGamepadImpl) touchSurfaceCount() int {
	if g.touch == nil {
		return 0
	}
	return 1
}

func (g *nativeGamepadImpl) touchSlotCount(surface int) int {
	if surface != 0 || g.touch == nil {
		return 0
	}
	return len(g.touch.slots)
}

func (g *nativeGamepadImpl) touchContactAt(surface, slot int) touchContact {
	if surface != 0 || g.touch == nil || slot < 0 || slot >= len(g.touch.slots) {
		return touchContact{}
	}
	return g.touch.slots[slot]
}
