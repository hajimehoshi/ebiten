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

// Package vmprotocol is the message protocol connecting a host process to a guest process.
//
// On connect, both ends exchange a handshake to confirm matching Ebitengine major and minor versions before
// interpreting the stream. Messages are named by their sender. The host sends one HostMessage
// operation at a time; the guest sends back a sequence of GuestMessages belonging to that operation
// — graphics-command batches, audio control and data, and queries, concluded by a done message — in
// lockstep. A query suspends the operation until the host answers it with the corresponding
// HostMessage.
//
// A message is encoded with gob. Its bulk payloads (vertices, indices, and pixels) are not part of the
// gob data: they follow it as raw length-prefixed data, so that each one is read into a buffer of
// exactly its size.
package vmprotocol

import (
	"bufio"
	"encoding/binary"
	"encoding/gob"
	"fmt"
	"image"
	"io"
	"net"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hajimehoshi/ebiten/v2/internal/color"
	"github.com/hajimehoshi/ebiten/v2/internal/gamepaddb"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver"
)

// HostMessageKind discriminates the messages a host sends to a guest: the HostMessageKindAnswer*
// kinds answer a guest query; the rest are operations for the guest to perform.
type HostMessageKind int

// The values follow iota: adding, inserting, or reordering kinds is a wire-affecting change (see
// VersionMajor and VersionMinor).
const (
	HostMessageKindSetOutsideSize HostMessageKind = iota
	HostMessageKindAdvanceTick
	HostMessageKindAdvanceFrame
	HostMessageKindPressKey
	HostMessageKindReleaseKey
	HostMessageKindMoveCursor
	HostMessageKindPressMouseButton
	HostMessageKindReleaseMouseButton
	HostMessageKindScrollWheel
	HostMessageKindTypeRune
	HostMessageKindUpdateGamepads
	HostMessageKindPressTouch
	HostMessageKindMoveTouch
	HostMessageKindReleaseTouch
	HostMessageKindClose

	// HostMessageKindReadAudio asks the guest to decode and return up to AudioMaxLenInBytes of one audio
	// player's samples (identified by AudioPlayerID). The guest answers with GuestMessageKindAudioData.
	HostMessageKindReadAudio

	// HostMessageKindAnswerReadPixelsAsync answers a read-back start, poll, or wait query.
	HostMessageKindAnswerReadPixelsAsync
	// HostMessageKindAnswerMaxImageSize answers a GuestMessageKindQueryMaxImageSize.
	HostMessageKindAnswerMaxImageSize
	// HostMessageKindAnswerDeviceScaleFactor answers a GuestMessageKindQueryDeviceScaleFactor.
	HostMessageKindAnswerDeviceScaleFactor
	// HostMessageKindAnswerColorSpace answers a GuestMessageKindQueryColorSpace.
	HostMessageKindAnswerColorSpace

	// HostMessageKindTextInputState delivers one text-input state for the guest text-input session
	// identified by TextInputID.
	HostMessageKindTextInputState
	// HostMessageKindEndTextInput ends the guest text-input session identified by TextInputID from the
	// host side (e.g. on focus loss). A committed TextInputState ends the session without this message.
	HostMessageKindEndTextInput

	// HostMessageKindScroll injects a scroll movement in device-independent pixels, feeding the guest's
	// scroll-delta values as HostMessageKindScrollWheel feeds the guest's wheel values.
	HostMessageKindScroll

	// HostMessageKindPinch injects a pinch gesture on a touchpad, feeding the guest's pinch-delta value.
	// X carries the change of the scale.
	HostMessageKindPinch

	// HostMessageKindRotate injects a rotation gesture on a touchpad, feeding the guest's rotation-delta
	// value. X carries the angle in radians, where a positive value is clockwise.
	HostMessageKindRotate
)

// HostMessage is a message the host sends to a guest: an operation to perform, or the answer to a
// guest query. Only the fields relevant to Kind are populated.
type HostMessage struct {
	Kind HostMessageKind

	// OutsideWidth and OutsideHeight are the size to give the guest's Layout, in device-independent
	// pixels. Set on SetOutsideSize.
	OutsideWidth  float64
	OutsideHeight float64

	// ScreenWidth and ScreenHeight are the size of the host-owned screen the guest renders into, in
	// pixels. Set on SetOutsideSize. They are sent separately from OutsideWidth and OutsideHeight,
	// which cannot represent the pixel count exactly at a fractional device scale factor.
	ScreenWidth  int
	ScreenHeight int

	// PressKey/ReleaseKey carry a ui.Key; PressMouseButton/ReleaseMouseButton carry a ui.MouseButton;
	// PressTouch/MoveTouch/ReleaseTouch carry a ui.TouchID.
	Code int

	// X and Y carry the cursor or touch position for MoveCursor, PressTouch, and MoveTouch.
	// For ScrollWheel and Scroll, they carry horizontal and vertical scroll amounts.
	// Pinch carries the change of the scale in X, and Rotate carries the angle in X.
	X float64
	Y float64

	// TypeRune.
	Rune rune

	// GamepadStates is the complete set of connected gamepads. Set on HostMessageKindUpdateGamepads; a
	// gamepad absent from it is disconnected.
	GamepadStates []GamepadState

	// Err is the query failure, if any, as a string (gob cannot carry an error value). Set on
	// HostMessageKindAnswerReadPixelsAsync.
	Err string

	// Pixels carries one buffer per region in a completed read-back answer.
	Pixels [][]byte

	// ReadbackID identifies an asynchronous read-back returned by a start query.
	ReadbackID uint64

	// ReadbackDone reports completion in a read-back poll or wait answer.
	ReadbackDone bool

	// MaxImageSize is set on HostMessageKindAnswerMaxImageSize.
	MaxImageSize int

	// ScaleFactor is set on HostMessageKindAnswerDeviceScaleFactor.
	ScaleFactor float64

	// ColorSpace is set on HostMessageKindAnswerColorSpace.
	ColorSpace color.ColorSpace

	// AudioPlayerID and AudioMaxLenInBytes are set on HostMessageKindReadAudio: the player to read from and
	// the maximum number of bytes to return.
	AudioPlayerID      int64
	AudioMaxLenInBytes int

	// TextInputID identifies the guest text-input session, matching GuestMessage.TextInputID. Set on
	// HostMessageKindTextInputState and HostMessageKindEndTextInput.
	TextInputID int64

	// TextInputState is the delivered text-input state. Set on HostMessageKindTextInputState.
	TextInputState TextInputState
}

// GamepadState is the forwarded state of one gamepad. The raw axes and buttons mirror the host's
// public gamepad view, where hats are folded into buttons; the standard maps hold the standard-layout
// view, with a present key meaning the standard button or axis is available.
type GamepadState struct {
	ID    int
	SDLID string
	Name  string

	// Axes holds each raw axis value, in -1..1.
	Axes []float64
	// Buttons holds each raw button's pressed state.
	Buttons []bool

	// StandardAxes and StandardButtons hold the standard-layout view; a key is present exactly when the
	// standard axis or button is available.
	StandardAxes    map[gamepaddb.StandardAxis]float64
	StandardButtons map[gamepaddb.StandardButton]GamepadStandardButtonState

	// TouchSurfaces holds the current touches of each touch surface; a surface without touches still
	// counts.
	TouchSurfaces [][]GamepadTouchState
}

// GamepadStandardButtonState is one standard-layout button's state: its pressed flag and its analog
// value in 0..1.
type GamepadStandardButtonState struct {
	Pressed bool
	Value   float64
}

// GamepadTouchState is one touch on a gamepad's touch surface.
type GamepadTouchState struct {
	// ID is the host's ID for the touch. A touch the previous HostMessageKindUpdateGamepads reported on
	// the same gamepad and surface with the same ID is the same touch; any other touch is a new one.
	ID int

	// X and Y are the touch's position, each in 0..1, with (0, 0) at the top left of the surface and
	// (1, 1) at its bottom right.
	X float64
	Y float64
}

// GuestMessageKind discriminates the messages a guest sends to the host.
type GuestMessageKind int

// The values follow iota: adding, inserting, or reordering kinds is a wire-affecting change (see
// VersionMajor and VersionMinor).
const (
	// GuestMessageKindDone concludes the guest's message sequence for an operation and carries the
	// operation's outcome (Err and Terminated). Exactly one concludes each operation, after any
	// number of other messages.
	GuestMessageKindDone GuestMessageKind = iota
	// GuestMessageKindGraphicsCommands carries a batch of graphics commands for the host to replay.
	// Zero or more precede the concluding GuestMessageKindDone within one operation.
	GuestMessageKindGraphicsCommands
	// GuestMessageKindQueryMaxImageSize asks the host for its graphics driver's maximum image size
	// before the guest can finish the operation. The host answers with
	// HostMessageKindAnswerMaxImageSize.
	GuestMessageKindQueryMaxImageSize
	// GuestMessageKindQueryDeviceScaleFactor asks the host for its current device scale factor before
	// the guest can finish the operation. The host answers with HostMessageKindAnswerDeviceScaleFactor.
	// Unlike the maximum image size it is not cached: the host's scale can change during a session
	// (e.g. the window moving to a monitor with a different DPI).
	GuestMessageKindQueryDeviceScaleFactor
	// GuestMessageKindQueryColorSpace asks the host for its graphics driver's color space before the
	// guest can finish the operation. The host answers with HostMessageKindAnswerColorSpace.
	GuestMessageKindQueryColorSpace
	// GuestMessageKindAudioControl carries the audio control changes since the last tick: the context's
	// sample rate and, for each player whose state changed, its playing flag and volume, or its removal
	// when closed. Zero or one precedes the concluding GuestMessageKindDone of an advance-tick operation.
	// The samples themselves are pulled separately (HostMessageKindReadAudio), so each guest player stays
	// its own stream, never mixed.
	GuestMessageKindAudioControl
	// GuestMessageKindAudioData answers a HostMessageKindReadAudio with one player's decoded samples and
	// whether its source has ended. It precedes the concluding GuestMessageKindDone of that operation.
	GuestMessageKindAudioData
	// GuestMessageKindRequestedTPS reports the guest game's requested ticks-per-second (RequestedTPS). The
	// guest sends it after a tick whenever the value changes, so a host pacing the guest itself can honor
	// its requested rate. Zero or one precedes the concluding GuestMessageKindDone of an advance-tick
	// operation.
	GuestMessageKindRequestedTPS
	// GuestMessageKindGamepadVibrations carries the gamepad vibrations the guest's game requested during
	// the tick, at most one per gamepad. Zero or one precedes the concluding GuestMessageKindDone of an
	// advance-tick operation.
	GuestMessageKindGamepadVibrations
	// GuestMessageKindVibration carries the device vibration the guest's game requested during the tick.
	// A device has a single vibration state, so at most one is sent per tick (the last request wins).
	// Zero or one precedes the concluding GuestMessageKindDone of an advance-tick operation.
	GuestMessageKindVibration
	// GuestMessageKindTextInput reports that the guest started a text-input session; the host
	// serves it with HostMessageKindTextInputState. Zero or more precede the concluding
	// GuestMessageKindDone of an advance-tick operation, in order.
	GuestMessageKindTextInput
	// GuestMessageKindTextInputEnd reports that the guest released a text-input session; the host
	// stops serving it and discards any composition it still holds. Zero or more precede the
	// concluding GuestMessageKindDone of an advance-tick operation, in order.
	GuestMessageKindTextInputEnd
	// GuestMessageKindCursorShape reports the guest game's requested cursor shape. The guest sends it
	// after a tick whenever the value changes, so a host can mirror the shape on its own cursor. Zero
	// or one precedes the concluding GuestMessageKindDone of an advance-tick operation.
	GuestMessageKindCursorShape

	// GuestMessageKindQueryReadPixelsAsync starts a read-back without waiting for the GPU.
	GuestMessageKindQueryReadPixelsAsync
	// GuestMessageKindQueryPollReadPixels polls the read-back identified by ReadbackID.
	GuestMessageKindQueryPollReadPixels
	// GuestMessageKindQueryWaitReadPixels waits for the read-back identified by ReadbackID.
	GuestMessageKindQueryWaitReadPixels
	// GuestMessageKindDisposeReadPixels releases the read-back identified by ReadbackID, without an answer.
	GuestMessageKindDisposeReadPixels
)

// GuestMessage is a message a guest sends to the host while handling an operation: recorded graphics
// commands, a query, or the operation's conclusion. Only the fields relevant to Kind are populated.
type GuestMessage struct {
	Kind GuestMessageKind

	// ReadbackID identifies the asynchronous read-back to poll, wait for, or release.
	ReadbackID uint64

	// Err is the deferred game error, if any, as a string (gob cannot carry an error value). Set on
	// GuestMessageKindDone.
	Err string

	// Terminated reports that the guest's Update signalled a regular termination (rather than failing).
	// It is kept distinct from Err so the host can map it back to the ebiten.Termination sentinel instead
	// of matching an error string. Set on GuestMessageKindDone.
	Terminated bool

	// GraphicsCommands is the batch of graphics commands the host must replay. Set on
	// GuestMessageKindGraphicsCommands.
	GraphicsCommands []GraphicsCommand

	// ReadImageID and ReadRegions identify the image and regions in a start read-back query.
	ReadImageID graphicsdriver.ImageID
	ReadRegions []image.Rectangle

	// AudioSampleRate is the guest audio context's sample rate, in per-channel samples per second. The
	// guest reports its own rate (it is not asked to match the host's); the host plays or inspects the
	// streams at it. Set on GuestMessageKindAudioControl.
	AudioSampleRate int

	// AudioControls carries the audio players whose control state changed since the last tick. Set on
	// GuestMessageKindAudioControl.
	AudioControls []AudioControl

	// AudioPCM is one player's decoded samples: 32-bit little-endian floats with two interleaved
	// channels, at AudioSampleRate, with the volume NOT applied. AudioEOF reports that the player's
	// source has ended (any final samples accompany it). Both set on GuestMessageKindAudioData.
	AudioPCM []byte
	AudioEOF bool

	// RequestedTPS is the guest game's requested ticks-per-second (what its game passed to
	// ebiten.SetTPS), which may be ebiten.SyncWithFPS. Set on GuestMessageKindRequestedTPS.
	RequestedTPS int

	// GamepadVibrations carries the gamepad vibrations requested during the tick, at most one per
	// gamepad. Set on GuestMessageKindGamepadVibrations.
	GamepadVibrations []GamepadVibration

	// Vibration carries the device vibration requested during the tick. Set on GuestMessageKindVibration.
	Vibration Vibration

	// StartTick is the guest's ebiten.Tick() during the tick that produced the message's per-tick payload.
	// Set on GuestMessageKindGamepadVibrations and GuestMessageKindVibration (when the vibration was
	// requested), on GuestMessageKindAudioControl (when a stream it reports first started), and on
	// GuestMessageKindTextInput (when the session started).
	StartTick int

	// CursorShape is the guest game's requested cursor shape, carrying a ui.CursorShape. Set on
	// GuestMessageKindCursorShape.
	CursorShape int

	// TextInputID identifies a guest text-input session. The guest assigns increasing IDs, unique
	// within a process. Set on GuestMessageKindTextInput and GuestMessageKindTextInputEnd.
	TextInputID int64

	// TextInputBounds is the caret rectangle in the guest's client-area device-independent pixels,
	// e.g. for placing an IME candidate window. Set on GuestMessageKindTextInput.
	TextInputBounds image.Rectangle

	// TextInputTextBeforeCaret and TextInputTextAfterCaret are the text around the guest's caret, for
	// IME prediction and surrounding-text replacement. Set on GuestMessageKindTextInput.
	TextInputTextBeforeCaret string
	TextInputTextAfterCaret  string
}

// GamepadVibration is one gamepad's requested vibration: its rumble magnitudes and how long they
// last. ID identifies the gamepad, matching GamepadState.ID.
type GamepadVibration struct {
	ID       int
	Duration time.Duration

	// StrongMagnitude and WeakMagnitude are the low- and high-frequency rumble intensities, in 0..1.
	StrongMagnitude float64
	WeakMagnitude   float64
}

// Vibration is a requested device vibration: how long it lasts and its magnitude, in 0..1.
type Vibration struct {
	Duration  time.Duration
	Magnitude float64
}

// AudioControl is one guest audio player's control state. The samples are pulled separately
// (HostMessageKindReadAudio); this carries only what the game changes from its Update.
type AudioControl struct {
	// ID identifies the guest player; it is stable for the player's lifetime and unique within a
	// session.
	ID int64

	// Playing reports whether the player is currently playing.
	Playing bool

	// Volume is the player's volume, which is 0 or larger. It is reported, not applied to the samples,
	// so the host can observe the raw stream and apply the volume itself.
	Volume float64

	// Closed reports that the guest player was removed — closed by the game, or reclaimed once it
	// finished and was abandoned; the host drops the stream. When set, the other control fields carry no
	// state.
	Closed bool
}

// TextInputCommitKind describes whether a TextInputState is a final commit and, if so, how it was
// produced.
type TextInputCommitKind int

const (
	// TextInputCommitKindNone marks a composition (preedit) update, not a commit.
	TextInputCommitKindNone TextInputCommitKind = iota

	// TextInputCommitKindRegular marks a commit whose triggering key press, if any, does not pass
	// through to the guest's game.
	TextInputCommitKindRegular

	// TextInputCommitKindWithPassthroughKey marks a commit whose triggering key press also passes
	// through to the guest's game.
	TextInputCommitKindWithPassthroughKey
)

// TextInputNoReplacement is the sentinel replacement range meaning no replacement: the committed
// text is inserted at the guest's caret.
const TextInputNoReplacement = -1

// TextInputState is one text-input event for a guest session: the current composition, or a final
// commit. A commit, and a state carrying an Err, end the session.
type TextInputState struct {
	// Text is the composition (preedit) text, or the committed text when CommitKind reports a commit.
	Text string

	// CompositionSelectionStartInBytes and CompositionSelectionEndInBytes are the selection within
	// Text, in bytes. Meaningful only for a composition.
	CompositionSelectionStartInBytes int
	CompositionSelectionEndInBytes   int

	// ReplacementStartInBytes and ReplacementEndInBytes are the byte range Text replaces in the joined
	// surrounding-text buffer the session started with. Meaningful only for a commit;
	// TextInputNoReplacement means an insert at the caret.
	ReplacementStartInBytes int
	ReplacementEndInBytes   int

	// CommitKind reports whether Text is a final commit and, if so, how it was produced.
	CommitKind TextInputCommitKind

	// Err is a text-inputting failure, if any, as a string (gob cannot carry an error value).
	Err string
}

// Encoder writes messages to a connection.
type Encoder struct {
	mu   sync.Mutex
	w    *bufio.Writer
	enc  *gob.Encoder
	bulk bulkWriter

	// commandsBuf holds the graphics commands of the message being encoded without their bulk payloads.
	commandsBuf []GraphicsCommand
}

// Decoder reads messages from a connection.
type Decoder struct {
	mu   sync.Mutex
	dec  *gob.Decoder
	bulk bulkReader
}

func NewEncoder(w io.Writer) *Encoder {
	bw := bufio.NewWriter(w)
	return &Encoder{
		w:    bw,
		enc:  gob.NewEncoder(bw),
		bulk: newBulkWriter(bw),
	}
}

func NewDecoder(r io.Reader) *Decoder {
	// gob reads exactly one message at a time from a reader that is also an io.ByteReader, so the bulk
	// payloads following a message are still unread when the message is decoded.
	br := bufio.NewReader(r)
	return &Decoder{
		dec:  gob.NewDecoder(br),
		bulk: newBulkReader(br),
	}
}

func (e *Encoder) EncodeHostMessage(msg *HostMessage) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	header := *msg
	header.Pixels = nil
	if err := e.enc.Encode(&header); err != nil {
		return err
	}
	if err := e.bulk.writeBytesList(msg.Pixels); err != nil {
		return err
	}
	return e.w.Flush()
}

func (d *Decoder) DecodeHostMessage(msg *HostMessage) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if err := d.dec.Decode(msg); err != nil {
		return err
	}
	pixels, err := d.bulk.readBytesList()
	if err != nil {
		return err
	}
	msg.Pixels = pixels
	return nil
}

func (e *Encoder) EncodeGuestMessage(msg *GuestMessage) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	// Drop the references to the caller's data whatever the outcome, keeping the capacity.
	defer func() {
		e.commandsBuf = slices.Delete(e.commandsBuf, 0, len(e.commandsBuf))
	}()
	e.commandsBuf = append(e.commandsBuf, msg.GraphicsCommands...)
	for i := range e.commandsBuf {
		c := &e.commandsBuf[i]
		c.Vertices = nil
		c.Indices = nil
		c.Pixels = nil
	}

	header := *msg
	header.GraphicsCommands = e.commandsBuf
	if err := e.enc.Encode(&header); err != nil {
		return err
	}
	for i := range msg.GraphicsCommands {
		c := &msg.GraphicsCommands[i]
		if err := e.bulk.writeFloat32s(c.Vertices); err != nil {
			return err
		}
		if err := e.bulk.writeUint32s(c.Indices); err != nil {
			return err
		}
		if err := e.bulk.writeBytesList(c.Pixels); err != nil {
			return err
		}
	}
	return e.w.Flush()
}

func (d *Decoder) DecodeGuestMessage(msg *GuestMessage) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if err := d.dec.Decode(msg); err != nil {
		return err
	}
	for i := range msg.GraphicsCommands {
		c := &msg.GraphicsCommands[i]
		var err error
		if c.Vertices, err = d.bulk.readFloat32s(); err != nil {
			return err
		}
		if c.Indices, err = d.bulk.readUint32s(); err != nil {
			return err
		}
		if c.Pixels, err = d.bulk.readBytesList(); err != nil {
			return err
		}
	}
	return nil
}

// GuestMessageEncoder encodes a guest message to the host. A post-tick hook receives one so a guest
// subsystem can forward its own messages without depending on the UI backend that owns the connection.
// *Encoder implements it.
type GuestMessageEncoder interface {
	EncodeGuestMessage(*GuestMessage) error
}

const (
	// VersionMajor is the Ebitengine major version supported by the protocol.
	VersionMajor = 2

	// VersionMinor is the Ebitengine minor version supported by the protocol.
	VersionMinor = 11
)

// handshakeMagic prefixes the handshake so a peer that isn't a vmguest (or speaks an incompatible
// preamble) is rejected with a clear error instead of misreading the stream.
const handshakeMagic = "ebvm"

// PerformHandshake exchanges and validates the protocol version over the connection, returning an
// error if the peer's magic or version does not match. Both ends call it once, before any other byte
// on the connection. Exactly one end must pass initiator=true.
func PerformHandshake(conn io.ReadWriter, initiator bool) error {
	// The preamble is raw fixed-size bytes rather than gob, so a mismatch is reported even when the
	// body encoding itself is what differs. The initiator sends first and the responder receives
	// first, so the exchange does not rely on the transport buffering a send ahead of a receive.
	if initiator {
		if err := writeHandshake(conn); err != nil {
			return fmt.Errorf("vmprotocol: sending the handshake failed: %w", err)
		}
		buf, err := readHandshake(conn)
		if err != nil {
			return fmt.Errorf("vmprotocol: receiving the peer's handshake failed: %w", err)
		}
		return validateHandshake(buf)
	}
	// Answer with the local preamble before validating the received one: if validation fails, the
	// initiator still receives the version it is mismatched against (instead of a bare connection
	// close).
	buf, err := readHandshake(conn)
	if err != nil {
		return fmt.Errorf("vmprotocol: receiving the peer's handshake failed: %w", err)
	}
	if err := writeHandshake(conn); err != nil {
		return fmt.Errorf("vmprotocol: sending the handshake failed: %w", err)
	}
	return validateHandshake(buf)
}

func writeHandshake(w io.Writer) error {
	return writeHandshakeVersion(w, VersionMajor, VersionMinor)
}

func writeHandshakeVersion(w io.Writer, major, minor uint16) error {
	var buf [8]byte
	copy(buf[0:4], handshakeMagic)
	binary.BigEndian.PutUint16(buf[4:6], major)
	binary.BigEndian.PutUint16(buf[6:8], minor)
	_, err := w.Write(buf[:])
	return err
}

func readHandshake(r io.Reader) ([8]byte, error) {
	var buf [8]byte
	_, err := io.ReadFull(r, buf[:])
	return buf, err
}

func validateHandshake(buf [8]byte) error {
	if string(buf[0:4]) != handshakeMagic {
		return fmt.Errorf("vmprotocol: not a vmguest connection (magic %q)", buf[0:4])
	}
	major := binary.BigEndian.Uint16(buf[4:6])
	minor := binary.BigEndian.Uint16(buf[6:8])
	if major != VersionMajor || minor != VersionMinor {
		return fmt.Errorf("vmprotocol: Ebitengine version mismatch: local %d.%d, peer %d.%d", VersionMajor, VersionMinor, major, minor)
	}
	return nil
}

// Endpoint is a host's listening address: the (network, address) pair a guest passes to net.Dial.
// Its URL form is what the host advertises via EBITENGINE_VM_ENDPOINT.
type Endpoint struct {
	// Network is "unix" or "tcp".
	Network string

	// Address is the absolute OS-native socket path, or host:port. The host may be a domain name or
	// an IP literal.
	Address string
}

// ParseEndpoint parses an endpoint URL, recovering the OS-native socket path. It inverts
// Endpoint.URL.
func ParseEndpoint(endpoint string) (Endpoint, error) {
	if p, ok := strings.CutPrefix(endpoint, "unix://"); ok {
		// The path keeps a leading slash. On Unix it is part of the absolute socket path; on Windows the
		// path can be drive-lettered (unix:///C:/foo), so the added slash is dropped to recover C:/foo.
		// Preserve the two leading slashes of UNC and device paths.
		if runtime.GOOS == "windows" && !strings.HasPrefix(p, "//") {
			p = strings.TrimPrefix(p, "/")
		}
		addr := filepath.FromSlash(p)
		if !filepath.IsAbs(addr) {
			return Endpoint{}, fmt.Errorf("vmprotocol: a unix endpoint address must be an absolute path: %s", endpoint)
		}
		return Endpoint{Network: "unix", Address: addr}, nil
	}
	if p, ok := strings.CutPrefix(endpoint, "tcp://"); ok {
		// The host may be an IP literal, a bracketed IPv6 literal, or a domain name; net.Dial resolves
		// names at dial time.
		if _, _, err := net.SplitHostPort(p); err != nil {
			return Endpoint{}, fmt.Errorf("vmprotocol: invalid tcp endpoint: %w", err)
		}
		return Endpoint{Network: "tcp", Address: p}, nil
	}
	return Endpoint{}, fmt.Errorf("vmprotocol: unsupported endpoint: %s", endpoint)
}

// URL builds the endpoint URL the host advertises. Unix paths use the file://-style form:
// unix:///path, and unix:///C:/path on Windows. ParseEndpoint inverts it.
func (e Endpoint) URL() (string, error) {
	switch e.Network {
	case "unix":
		// A relative path would be resolved against the dialing process's own working directory, not
		// the listener's, so it cannot name the listener's socket reliably.
		if !filepath.IsAbs(e.Address) {
			return "", fmt.Errorf("vmprotocol: a unix endpoint address must be an absolute path: %s", e.Address)
		}
		// Normalize to forward slashes and ensure a leading slash so the result is a file://-style URL
		// on every OS (a Windows drive-lettered path is absolute yet has no leading slash).
		p := filepath.ToSlash(e.Address)
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		return "unix://" + p, nil
	case "tcp":
		if _, _, err := net.SplitHostPort(e.Address); err != nil {
			return "", fmt.Errorf("vmprotocol: invalid tcp endpoint: %w", err)
		}
		return "tcp://" + e.Address, nil
	default:
		return "", fmt.Errorf("vmprotocol: unsupported endpoint network: %s", e.Network)
	}
}
