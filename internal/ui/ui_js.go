// Copyright 2015 Hajime Hoshi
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

package ui

import (
	stdcontext "context"
	"errors"
	"math"
	"sync"
	"sync/atomic"
	"syscall/js"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/hajimehoshi/ebiten/v2/internal/clock"
	"github.com/hajimehoshi/ebiten/v2/internal/color"
	"github.com/hajimehoshi/ebiten/v2/internal/file"
	"github.com/hajimehoshi/ebiten/v2/internal/gamepad"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver"
	"github.com/hajimehoshi/ebiten/v2/internal/graphicsdriver/opengl"
	"github.com/hajimehoshi/ebiten/v2/internal/hook"
)

type graphicsDriverCreatorImpl struct {
	canvas     js.Value
	colorSpace color.ColorSpace
}

func (g *graphicsDriverCreatorImpl) newAuto() (graphicsdriver.Graphics, GraphicsLibrary, error) {
	graphics, err := g.newOpenGL()
	return graphics, GraphicsLibraryOpenGL, err
}

func (g *graphicsDriverCreatorImpl) newOpenGL() (graphicsdriver.Graphics, error) {
	return opengl.NewGraphics(g.canvas, g.colorSpace)
}

func (*graphicsDriverCreatorImpl) newDirectX() (graphicsdriver.Graphics, error) {
	return nil, errors.New("ui: DirectX is not supported in this environment")
}

func (*graphicsDriverCreatorImpl) newMetal() (graphicsdriver.Graphics, error) {
	return nil, errors.New("ui: Metal is not supported in this environment")
}

func (*graphicsDriverCreatorImpl) newPlayStation5() (graphicsdriver.Graphics, error) {
	return nil, errors.New("ui: PlayStation 5 is not supported in this environment")
}

var (
	stringNone        = js.ValueOf("none")
	stringTransparent = js.ValueOf("transparent")
)

func driverCursorShapeToCSSCursor(cursor CursorShape) string {
	switch cursor {
	case CursorShapeDefault:
		return "default"
	case CursorShapeText:
		return "text"
	case CursorShapeCrosshair:
		return "crosshair"
	case CursorShapePointer:
		return "pointer"
	case CursorShapeEWResize:
		return "ew-resize"
	case CursorShapeNSResize:
		return "ns-resize"
	case CursorShapeNESWResize:
		return "nesw-resize"
	case CursorShapeNWSEResize:
		return "nwse-resize"
	case CursorShapeMove:
		return "move"
	case CursorShapeNotAllowed:
		return "not-allowed"
	}
	return "auto"
}

type userInterfaceImpl struct {
	graphicsDriver graphicsdriver.Graphics

	runnableOnUnfocused atomic.Bool
	fpsMode             atomic.Int32
	renderingScheduled  atomic.Bool
	cursorMode          CursorMode
	cursorPrevMode      CursorMode
	captureCursorLater  bool
	cursorShape         CursorShape
	onceUpdateCalled    bool
	lastCaptureExitTime time.Time
	hiDPIEnabled        atomic.Bool

	context             *context
	inputState          InputState
	cursorXInClient     float64
	cursorYInClient     float64
	origCursorXInClient float64
	origCursorYInClient float64
	touchesInClient     []touchInClient
	touchIDs            touchIDAllocator

	// controlKeyInMouseEvent is ctrlKey of the last mouse event. Mouse events reach the canvas under the
	// pointer even when it does not have the focus, unlike keyboard events.
	controlKeyInMouseEvent bool

	// inGesture reports whether a gesture that Safari reports with gesture events is in progress.
	// gestureScale and gestureRotation are the scale and the angle in degrees the gesture has reached,
	// as the events report them as totals from the start of the gesture.
	inGesture       bool
	gestureScale    float64
	gestureRotation float64

	savedCursorX              float64
	savedCursorY              float64
	savedOutsideWidth         float64
	savedOutsideHeight        float64
	outsideSizeUnchangedCount int

	keyboardLayoutMap     js.Value
	keyboardLayoutMapTime time.Time
	// keyboardLayoutMapRequested is true once getLayoutMap has been requested
	// in the current tick, even if the request failed. This is reset every
	// tick so that a failing request is retried
	// at most once per tick, not on every KeyName call.
	keyboardLayoutMapRequested bool

	textInputFocusedFunc func() bool

	// gameEnded reports whether the game has ended. gameEnded is guarded by mu.
	gameEnded bool

	mu         sync.Mutex
	dropFileMu sync.Mutex
}

var (
	window                = js.Global().Get("window")
	document              = js.Global().Get("document")
	screen                = js.Global().Get("screen")
	body                  js.Value
	canvas                js.Value
	requestAnimationFrame = js.Global().Get("requestAnimationFrame")
	setTimeout            = js.Global().Get("setTimeout")
	clearTimeout          = js.Global().Get("clearTimeout")
)

var (
	documentHasFocus = document.Get("hasFocus").Call("bind", document)
	documentHidden   = js.Global().Get("Object").Call("getOwnPropertyDescriptor", js.Global().Get("Document").Get("prototype"), "hidden").Get("get").Call("bind", document)
)

func (u *UserInterface) SetFullscreen(fullscreen bool) {
	if !canvas.Truthy() {
		return
	}
	if !document.Truthy() {
		return
	}
	if fullscreen == u.IsFullscreen() {
		return
	}

	if u.cursorMode == CursorModeCaptured {
		u.saveCursorPosition()
	}

	if fullscreen {
		f := canvas.Get("requestFullscreen")
		if !f.Truthy() {
			f = canvas.Get("webkitRequestFullscreen")
		}
		if !f.Truthy() {
			return
		}
		f.Call("bind", canvas).Invoke()
		return
	}

	f := document.Get("exitFullscreen")
	if !f.Truthy() {
		f = document.Get("webkitExitFullscreen")
	}
	if !f.Truthy() {
		return
	}
	f.Call("bind", document).Invoke()
}

func (u *UserInterface) IsFullscreen() bool {
	if !document.Truthy() {
		return false
	}
	if !document.Get("fullscreenElement").Truthy() && !document.Get("webkitFullscreenElement").Truthy() {
		return false
	}
	return true
}

func (u *UserInterface) IsFocused() bool {
	return u.isFocused()
}

func (u *UserInterface) SetRunnableOnUnfocused(runnableOnUnfocused bool) {
	u.runnableOnUnfocused.Store(runnableOnUnfocused)
	clock.SetDurationSuspended(u.suspended())
}

func (u *UserInterface) IsRunnableOnUnfocused() bool {
	return u.runnableOnUnfocused.Load()
}

func (u *UserInterface) FPSMode() FPSModeType {
	return FPSModeType(u.fpsMode.Load())
}

func (u *UserInterface) SetFPSMode(mode FPSModeType) {
	u.fpsMode.Store(int32(mode))
}

func (u *UserInterface) ScheduleFrame() {
	u.renderingScheduled.Store(true)
}

func (u *UserInterface) CursorMode() CursorMode {
	if !canvas.Truthy() {
		return CursorModeHidden
	}
	return u.cursorMode
}

func (u *UserInterface) SetCursorMode(mode CursorMode) {
	if mode == CursorModeCaptured && !u.canCaptureCursor() {
		u.captureCursorLater = true
		return
	}
	u.setCursorMode(mode)
}

func (u *UserInterface) setCursorMode(mode CursorMode) {
	u.captureCursorLater = false

	if !canvas.Truthy() {
		return
	}
	if u.cursorMode == mode {
		return
	}
	// Remember the previous cursor mode in the case when the pointer lock exits by pressing ESC.
	u.cursorPrevMode = u.cursorMode
	if u.cursorMode == CursorModeCaptured {
		document.Call("exitPointerLock")
		u.lastCaptureExitTime = time.Now()
	}
	u.cursorMode = mode
	switch mode {
	case CursorModeVisible:
		canvas.Get("style").Set("cursor", driverCursorShapeToCSSCursor(u.cursorShape))
	case CursorModeHidden:
		canvas.Get("style").Set("cursor", stringNone)
	case CursorModeCaptured:
		canvas.Call("requestPointerLock")
	}
}

func (u *UserInterface) recoverCursorMode() {
	if u.cursorPrevMode == CursorModeCaptured {
		panic("ui: cursorPrevMode must not be CursorModeCaptured at recoverCursorMode")
	}
	u.SetCursorMode(u.cursorPrevMode)
}

func (u *UserInterface) CursorShape() CursorShape {
	if !canvas.Truthy() {
		return CursorShapeDefault
	}
	return u.cursorShape
}

func (u *UserInterface) SetCursorShape(shape CursorShape) {
	if !canvas.Truthy() {
		return
	}
	if u.cursorShape == shape {
		return
	}

	u.cursorShape = shape
	if u.cursorMode == CursorModeVisible {
		canvas.Get("style").Set("cursor", driverCursorShapeToCSSCursor(u.cursorShape))
	}
}

func (u *UserInterface) outsideSize() (float64, float64) {
	if document.Truthy() {
		bw := body.Get("clientWidth").Float()
		bh := body.Get("clientHeight").Float()
		return bw, bh
	}

	// Node.js
	return 640, 480
}

func (u *UserInterface) suspended() bool {
	if u.runnableOnUnfocused.Load() {
		return false
	}
	return !u.isFocused()
}

func (u *UserInterface) isFocused() bool {
	if !documentHasFocus.Invoke().Bool() {
		return false
	}
	if documentHidden.Invoke().Bool() {
		return false
	}
	return true
}

// canCaptureCursor reports whether a cursor can be captured or not now.
// Just after escaping from a capture, a browser might not be able to capture a cursor (#2693).
// If it is too early to capture a cursor, Ebitengine tries to delay it.
//
// See also https://w3c.github.io/pointerlock/#extensions-to-the-element-interface
//
// > Pointer lock is a transient activation-gated API, therefore a requestPointerLock() call
// > MUST fail if the relevant global object of this does not have transient activation.
// > This prevents locking upon initial navigation or re-acquiring lock without user's attention.
func (u *UserInterface) canCaptureCursor() bool {
	// 1.5 [sec] seems enough in the real world.
	return time.Since(u.lastCaptureExitTime) >= 1500*time.Millisecond
}

func (u *UserInterface) update() (suspended bool, err error) {
	if u.captureCursorLater && u.canCaptureCursor() {
		u.setCursorMode(CursorModeCaptured)
	}

	suspended = u.suspended()
	clock.SetDurationSuspended(suspended)
	if suspended {
		return true, hook.SuspendAudio()
	}
	if err := hook.ResumeAudio(); err != nil {
		return false, err
	}
	return false, u.updateImpl(false)
}

func (u *UserInterface) updateImpl(force bool) (err error) {
	// Guard updateImpl as this function cannot be invoked until this finishes (#2339).
	u.mu.Lock()
	defer u.mu.Unlock()

	// context can be nil when an event is fired but the loop doesn't start yet (#1928).
	if u.context == nil {
		return nil
	}

	// A forced frame can be waiting for mu while the game ends, e.g. by Termination (#3939).
	if u.gameEnded || u.error() != nil {
		return nil
	}
	// Any error from a frame ends the game. Mark it before mu is released.
	defer func() {
		if err != nil {
			u.gameEnded = true
		}
	}()

	u.expireKeyboardLayoutMap()

	if err := gamepad.Update(0, nil); err != nil {
		return err
	}

	// TODO: If DeviceScaleFactor changes, call updateScreenSize.
	// Now there is not a good way to detect the change.
	// See also https://crbug.com/123694.

	w, h := u.outsideSize()
	sw, sh := u.screenSize()
	if force {
		if err := u.context.forceUpdateFrame(u.graphicsDriver, w, h, sw, sh, theMonitor.DeviceScaleFactor(), u); err != nil {
			return err
		}
	} else {
		if err := u.context.updateFrame(u.graphicsDriver, w, h, sw, sh, theMonitor.DeviceScaleFactor(), u, true); err != nil {
			return err
		}
	}
	return nil
}

func (u *UserInterface) needsUpdate() bool {
	scheduled := u.renderingScheduled.Swap(false)
	if u.FPSMode() != FPSModeVsyncOffMinimum {
		return true
	}
	if !u.onceUpdateCalled {
		return true
	}
	if scheduled {
		return true
	}
	// TODO: Watch the gamepad state?
	return false
}

// setGameEnded marks the game as ended, after which updateImpl does nothing.
func (u *UserInterface) setGameEnded() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.gameEnded = true
}

func (u *UserInterface) loopGame() error {
	// Browser callbacks can still request forced frames after the loop ends.
	defer u.setGameEnded()

	// Initialize the screen size first (#3034).
	// If ebiten.SetRunnableOnUnfocused(false) and the canvas is not focused,
	// suspended() returns true and the update routine cannot start.
	u.updateScreenSize()

	// The loop ends with the first error from a frame or from the audio watcher.
	g, ctx := errgroup.WithContext(stdcontext.Background())

	var cf js.Func
	// call calls cf with no receiver and no arguments.
	var call js.Value
	f := func() error {
		if ctx.Err() != nil {
			return nil
		}
		if err := u.error(); err != nil {
			return err
		}
		if u.needsUpdate() {
			suspended, err := u.update()
			if err != nil {
				return err
			}
			if suspended {
				u.ScheduleFrame()
			} else {
				u.onceUpdateCalled = true
			}
		}
		switch u.FPSMode() {
		case FPSModeVsyncOn:
			requestAnimationFrame.Invoke(call)
		case FPSModeVsyncOffMaximum:
			setTimeout.Invoke(call, 0)
		case FPSModeVsyncOffMinimum:
			requestAnimationFrame.Invoke(call)
		}
		return nil
	}

	// TODO: Should cf be released after the game ends?
	cf = js.FuncOf(func(this js.Value, args []js.Value) any {
		// f can be blocked but callbacks must not be blocked. Create a goroutine (#1161).
		g.Go(f)
		return nil
	})
	call = js.Global().Get("Reflect").Get("apply").Call("bind", nil, cf, js.Undefined(), js.Global().Get("Array").New())

	// Run the first frame asynchronously so that the audio watcher below starts right away.
	g.Go(f)

	// Run another loop to watch suspended() as the above update function is never called when the tab is hidden.
	// To check the document's visibility, visibilitychange event should usually be used. However, this event is
	// not reliable and sometimes it is not fired (#961). Then, watch the state regularly instead.
	g.Go(func() error {
		const interval = 100 * time.Millisecond
		t := time.NewTicker(interval)
		defer func() {
			t.Stop()

			// This is a dirty hack. (*time.Ticker).Stop() just marks the timer 'deleted' [1] and
			// something might run even after Stop. On Wasm, this causes an issue to execute Go program
			// even after finishing (#1027). Sleep for the interval time duration to ensure that
			// everything related to the timer is finished.
			//
			// [1] runtime.deltimer
			time.Sleep(interval)
		}()

		for {
			select {
			case <-t.C:
				suspended := u.suspended()
				clock.SetDurationSuspended(suspended)
				if suspended {
					if err := hook.SuspendAudio(); err != nil {
						return err
					}
				} else {
					if err := hook.ResumeAudio(); err != nil {
						return err
					}
				}
			case <-ctx.Done():
				return nil
			}
		}
	})

	// Wait returns the first error once the audio watcher and a frame in flight have finished.
	return g.Wait()
}

// waitForBody waits until the document has its body, and returns an error if the document has no
// body even though no load event is pending anymore.
func waitForBody() error {
	if document.Get("body").Truthy() {
		return nil
	}

	ch := make(chan struct{})
	onLoad := js.FuncOf(func(this js.Value, args []js.Value) any {
		close(ch)
		return nil
	})
	window.Call("addEventListener", "load", onLoad)
	defer func() {
		window.Call("removeEventListener", "load", onLoad)
		onLoad.Release()
	}()

	switch document.Get("readyState").String() {
	case "loading", "interactive":
		<-ch
	default:
		// The load event is fired in the very task making readyState "complete", so it can still be
		// pending even now, as when this function is called from a readystatechange handler. The
		// event is fired before the tasks added after it, so waiting for it only until a task added
		// here is run is enough: if that task is run first, the event was already fired and the
		// listener is never invoked.
		// https://html.spec.whatwg.org/multipage/parsing.html#the-end
		done := make(chan struct{})
		onTimeout := js.FuncOf(func(this js.Value, args []js.Value) any {
			close(done)
			return nil
		})
		timeoutID := setTimeout.Invoke(onTimeout, 0)
		defer func() {
			clearTimeout.Invoke(timeoutID)
			onTimeout.Release()
		}()
		select {
		case <-ch:
		case <-done:
		}
	}

	if !document.Get("body").Truthy() {
		return errors.New("ui: document.body is not found even after the document was loaded")
	}
	return nil
}

func (u *UserInterface) init() error {
	u.userInterfaceImpl = userInterfaceImpl{
		savedCursorX: math.NaN(),
		savedCursorY: math.NaN(),
	}

	u.runnableOnUnfocused.Store(true)
	u.hiDPIEnabled.Store(true)

	// document is undefined on node.js
	if !document.Truthy() {
		return nil
	}

	if err := waitForBody(); err != nil {
		return err
	}
	body = document.Get("body")

	u.setWindowEventHandlers(window)

	// Record suspension before browsers throttle background timers.
	onSuspensionChange := js.FuncOf(func(this js.Value, args []js.Value) any {
		clock.SetDurationSuspended(u.suspended())
		return nil
	})
	document.Call("addEventListener", "visibilitychange", onSuspensionChange)
	window.Call("addEventListener", "blur", onSuspensionChange)
	window.Call("addEventListener", "focus", onSuspensionChange)

	// Adjust the initial scale to 1.
	// https://developer.mozilla.org/en/docs/Mozilla/Mobile/Viewport_meta_tag
	meta := document.Call("createElement", "meta")
	meta.Set("name", "viewport")
	meta.Set("content", "width=device-width, initial-scale=1")
	document.Get("head").Call("appendChild", meta)

	canvas = document.Call("createElement", "canvas")
	canvas.Set("width", 16)
	canvas.Set("height", 16)

	document.Get("body").Call("appendChild", canvas)

	htmlStyle := document.Get("documentElement").Get("style")
	htmlStyle.Set("height", "100%")
	htmlStyle.Set("margin", "0")
	htmlStyle.Set("padding", "0")

	bodyStyle := document.Get("body").Get("style")
	bodyStyle.Set("backgroundColor", "#000")
	bodyStyle.Set("height", "100%")
	bodyStyle.Set("margin", "0")
	bodyStyle.Set("padding", "0")

	canvasStyle := canvas.Get("style")
	canvasStyle.Set("width", "100%")
	canvasStyle.Set("height", "100%")
	canvasStyle.Set("margin", "0")
	canvasStyle.Set("padding", "0")
	canvasStyle.Set("display", "block")

	// Make the canvas focusable.
	canvas.Call("setAttribute", "tabindex", 1)
	canvas.Get("style").Set("outline", "none")

	u.setCanvasEventHandlers(canvas)

	// Pointer Lock
	document.Call("addEventListener", "pointerlockchange", js.FuncOf(func(this js.Value, args []js.Value) any {
		if document.Get("pointerLockElement").Truthy() {
			return nil
		}
		// Recover the state correctly when the pointer lock exits.

		// A user can exit the pointer lock by pressing ESC. In this case, sync the cursor mode state.
		if u.cursorMode == CursorModeCaptured {
			u.recoverCursorMode()
		}
		u.recoverCursorPosition()
		return nil
	}))
	document.Call("addEventListener", "pointerlockerror", js.FuncOf(func(this js.Value, args []js.Value) any {
		js.Global().Get("console").Call("error", "pointerlockerror event is fired. 'sandbox=\"allow-pointer-lock\"' might be required at an iframe. This function on browsers must be called as a result of a gestural interaction or orientation change.")
		if u.cursorMode == CursorModeCaptured {
			u.recoverCursorMode()
		}
		u.recoverCursorPosition()
		return nil
	}))
	document.Call("addEventListener", "fullscreenerror", js.FuncOf(func(this js.Value, args []js.Value) any {
		js.Global().Get("console").Call("error", "fullscreenerror event is fired. 'allow=\"fullscreen\"' or 'allowfullscreen' might be required at an iframe. This function on browsers must be called as a result of a gestural interaction or orientation change.")
		return nil
	}))
	document.Call("addEventListener", "webkitfullscreenerror", js.FuncOf(func(this js.Value, args []js.Value) any {
		js.Global().Get("console").Call("error", "webkitfullscreenerror event is fired. 'allow=\"fullscreen\"' or 'allowfullscreen' might be required at an iframe. This function on browsers must be called as a result of a gestural interaction or orientation change.")
		return nil
	}))

	return nil
}

func (u *UserInterface) setWindowEventHandlers(v js.Value) {
	v.Call("addEventListener", "resize", js.FuncOf(func(this js.Value, args []js.Value) any {
		u.onResize()
		return nil
	}))
}

func (u *UserInterface) onResize() {
	// updateImpl can block. Use goroutine.
	// See https://pkg.go.dev/syscall/js#FuncOf.
	go func() {
		u.mu.Lock()
		u.updateScreenSize()
		u.mu.Unlock()

		if err := u.updateImpl(true); err != nil {
			u.setError(err)
			return
		}
	}()
}

// SetTextInputFocusedFunc registers a function reporting whether an element
// receiving text input has the DOM focus.
func (u *UserInterface) SetTextInputFocusedFunc(f func() bool) {
	u.textInputFocusedFunc = f
}

// FocusCanvas moves the DOM focus to the canvas.
func (u *UserInterface) FocusCanvas() {
	if !canvas.Truthy() {
		return
	}
	canvas.Call("focus")
}

func (u *UserInterface) isTextInputFocused() bool {
	if u.textInputFocusedFunc == nil {
		return false
	}
	return u.textInputFocusedFunc()
}

func (u *UserInterface) setCanvasEventHandlers(v js.Value) {
	if resizeObserver := js.Global().Get("ResizeObserver"); resizeObserver.Truthy() {
		observer := resizeObserver.New(js.FuncOf(func(this js.Value, args []js.Value) any {
			u.onResize()
			return nil
		}))
		observer.Call("observe", v)
	}

	// Keyboard
	v.Call("addEventListener", "keydown", js.FuncOf(func(this js.Value, args []js.Value) any {
		// Focus the canvas explicitly to activate the game (#961).
		v.Call("focus")

		e := args[0]
		e.Call("preventDefault")
		if err := u.updateInputFromEvent(e); err != nil {
			u.setError(err)
			return nil
		}
		return nil
	}))
	v.Call("addEventListener", "keyup", js.FuncOf(func(this js.Value, args []js.Value) any {
		e := args[0]
		e.Call("preventDefault")
		if err := u.updateInputFromEvent(e); err != nil {
			u.setError(err)
			return nil
		}
		return nil
	}))

	// Mouse
	v.Call("addEventListener", "mousedown", js.FuncOf(func(this js.Value, args []js.Value) any {
		// Focus the canvas explicitly to activate the game (#961).
		// Taking the focus from the text input element would dismiss a virtual keyboard.
		if !u.isTextInputFocused() {
			v.Call("focus")
		}

		e := args[0]
		e.Call("preventDefault")
		if err := u.updateInputFromEvent(e); err != nil {
			u.setError(err)
			return nil
		}
		return nil
	}))
	v.Call("addEventListener", "mouseup", js.FuncOf(func(this js.Value, args []js.Value) any {
		e := args[0]
		e.Call("preventDefault")
		if err := u.updateInputFromEvent(e); err != nil {
			u.setError(err)
			return nil
		}
		return nil
	}))
	v.Call("addEventListener", "mousemove", js.FuncOf(func(this js.Value, args []js.Value) any {
		e := args[0]
		e.Call("preventDefault")
		if err := u.updateInputFromEvent(e); err != nil {
			u.setError(err)
			return nil
		}
		return nil
	}))
	v.Call("addEventListener", "wheel", js.FuncOf(func(this js.Value, args []js.Value) any {
		e := args[0]
		e.Call("preventDefault")
		if err := u.updateInputFromEvent(e); err != nil {
			u.setError(err)
			return nil
		}
		return nil
	}))

	// Touch
	v.Call("addEventListener", "touchstart", js.FuncOf(func(this js.Value, args []js.Value) any {
		// Focus the canvas explicitly to activate the game (#961).
		// Taking the focus from the text input element would dismiss a virtual keyboard.
		if !u.isTextInputFocused() {
			v.Call("focus")
		}

		e := args[0]
		e.Call("preventDefault")
		if err := u.updateInputFromEvent(e); err != nil {
			u.setError(err)
			return nil
		}
		return nil
	}))
	v.Call("addEventListener", "touchend", js.FuncOf(func(this js.Value, args []js.Value) any {
		e := args[0]
		e.Call("preventDefault")
		if err := u.updateInputFromEvent(e); err != nil {
			u.setError(err)
			return nil
		}
		return nil
	}))
	v.Call("addEventListener", "touchcancel", js.FuncOf(func(this js.Value, args []js.Value) any {
		e := args[0]
		e.Call("preventDefault")
		if err := u.updateInputFromEvent(e); err != nil {
			u.setError(err)
			return nil
		}
		return nil
	}))
	v.Call("addEventListener", "touchmove", js.FuncOf(func(this js.Value, args []js.Value) any {
		e := args[0]
		e.Call("preventDefault")
		if err := u.updateInputFromEvent(e); err != nil {
			u.setError(err)
			return nil
		}
		return nil
	}))

	// Gestures on a touchpad in Safari
	for _, name := range []string{"gesturestart", "gesturechange", "gestureend"} {
		v.Call("addEventListener", name, js.FuncOf(func(this js.Value, args []js.Value) any {
			e := args[0]
			// Prevent the page from being zoomed.
			e.Call("preventDefault")
			if err := u.updateInputFromEvent(e); err != nil {
				u.setError(err)
				return nil
			}
			return nil
		}))
	}

	// Context menu
	v.Call("addEventListener", "contextmenu", js.FuncOf(func(this js.Value, args []js.Value) any {
		e := args[0]
		e.Call("preventDefault")
		return nil
	}))

	// Context
	v.Call("addEventListener", "webglcontextlost", js.FuncOf(func(this js.Value, args []js.Value) any {
		e := args[0]
		e.Call("preventDefault")
		window.Get("location").Call("reload")
		return nil
	}))

	// Drop
	v.Call("addEventListener", "dragover", js.FuncOf(func(this js.Value, args []js.Value) any {
		e := args[0]
		e.Call("preventDefault")
		return nil
	}))
	v.Call("addEventListener", "drop", js.FuncOf(func(this js.Value, args []js.Value) any {
		e := args[0]
		e.Call("preventDefault")
		data := e.Get("dataTransfer")
		if !data.Truthy() {
			return nil
		}

		go u.appendDroppedFiles(data)
		return nil
	}))

	// Blur
	v.Call("addEventListener", "blur", js.FuncOf(func(this js.Value, args []js.Value) any {
		// The browser might not dispatch touchend or touchcancel for the touches that are down.
		u.releaseAllInputs()
		u.inGesture = false
		return nil
	}))
}

func (u *UserInterface) appendDroppedFiles(data js.Value) {
	u.dropFileMu.Lock()
	defer u.dropFileMu.Unlock()
	items := data.Get("items")

	var entries []js.Value
	for i := range items.Length() {
		kind := items.Index(i).Get("kind").String()
		switch kind {
		case "file":
			// webkitGetAsEntry can return null even for a "file" item, depending on the drag source.
			entry := items.Index(i).Call("webkitGetAsEntry")
			if !entry.Truthy() {
				continue
			}
			filesystem := entry.Get("filesystem")
			if !filesystem.Truthy() {
				continue
			}
			root := filesystem.Get("root")
			if !root.Truthy() {
				continue
			}
			entries = append(entries, root)
		}
	}
	if len(entries) > 0 {
		fs, err := file.NewFileEntryFS(entries)
		if err != nil {
			u.setError(err)
			return
		}
		u.inputState.DroppedFiles = fs
	}
}

func (u *UserInterface) forceUpdateOnMinimumFPSMode() {
	if u.FPSMode() != FPSModeVsyncOffMinimum {
		return
	}

	// updateImpl can block. Use goroutine.
	// See https://pkg.go.dev/syscall/js#FuncOf.
	go func() {
		if err := u.updateImpl(true); err != nil {
			u.setError(err)
		}
	}()
}

func (u *UserInterface) shouldFocusFirst(options *RunOptions) bool {
	if options.InitUnfocused {
		return false
	}
	if !window.Truthy() {
		return false
	}

	// Do not focus the canvas when the current document is in an iframe.
	// Otherwise, the parent page tries to focus the iframe on every loading, which is annoying (#1373).
	parent := window.Get("parent")
	isInIframe := !window.Get("location").Equal(parent.Get("location"))
	if !isInIframe {
		return true
	}

	return false
}

func (u *UserInterface) initOnMainThread(options *RunOptions) error {
	u.setRunning(true)

	u.hiDPIEnabled.Store(!options.DisableHiDPI)

	if u.shouldFocusFirst(options) {
		canvas.Call("focus")
	}

	g, lib, err := newGraphicsDriver(&graphicsDriverCreatorImpl{
		canvas:     canvas,
		colorSpace: options.ColorSpace,
	}, options.GraphicsLibrary)
	if err != nil {
		return err
	}
	u.graphicsDriver = g
	u.setGraphicsLibrary(lib)

	if bodyStyle := document.Get("body").Get("style"); options.ScreenTransparent {
		bodyStyle.Set("backgroundColor", "transparent")
	} else {
		bodyStyle.Set("backgroundColor", "#000")
	}

	return nil
}

// screenSize returns the size of the drawing buffer the screen is rendered into, in pixels.
func (u *UserInterface) screenSize() (int, int) {
	// TODO: The drawing buffer's size is the size updateScreenSize asks for, so it is scaled by
	// the device pixel ratio there rather than reported in device pixels by the browser. Use a
	// ResizeObserver's devicePixelContentBoxSize, which is measured in device pixels, once it is
	// available across browsers.
	if g, ok := u.graphicsDriver.(interface{ ScreenFramebufferSize() (int, int) }); ok {
		return g.ScreenFramebufferSize()
	}
	// Node.js has no canvas, and so no drawing buffer to report.
	w, h := u.outsideSize()
	f := theMonitor.DeviceScaleFactor()
	return int(w * f), int(h * f)
}

func (u *UserInterface) updateScreenSize() {
	if document.Truthy() {
		body := document.Get("body")
		f := theMonitor.DeviceScaleFactor()
		bw := int(body.Get("clientWidth").Float() * f)
		bh := int(body.Get("clientHeight").Float() * f)
		canvas.Set("width", bw)
		canvas.Set("height", bh)
	}
}

func (u *UserInterface) readInputState(inputState *InputState) {
	u.inputState.copyAndReset(inputState)
	u.keyboardLayoutMapRequested = false
}

func (u *UserInterface) expireKeyboardLayoutMap() {
	// Draw can run with TPS set to zero, so expire cached maps or failed
	// requests at frame boundaries rather than relying on the next tick.
	if (u.keyboardLayoutMapRequested || !u.keyboardLayoutMap.IsUndefined()) && time.Since(u.keyboardLayoutMapTime) >= time.Second {
		u.keyboardLayoutMap = js.Value{}
		u.keyboardLayoutMapRequested = false
	}
}

func (u *UserInterface) Window() Window {
	return &nullWindow{}
}

type Monitor struct {
	deviceScaleFactor     float64
	deviceScaleFactorTime time.Time
	mu                    sync.Mutex
}

var theMonitor = &Monitor{}

func (m *Monitor) Name() string {
	return ""
}

func (m *Monitor) DeviceScaleFactor() float64 {
	if !theUI.hiDPIEnabled.Load() {
		return 1
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// devicePixelRatio can change, but reading it is too expensive to repeat on every call.
	now := time.Now()
	if !m.deviceScaleFactorTime.IsZero() && now.Sub(m.deviceScaleFactorTime) < time.Second {
		return m.deviceScaleFactor
	}

	ratio := window.Get("devicePixelRatio").Float()
	if ratio == 0 {
		ratio = 1
	}
	m.deviceScaleFactor = ratio
	m.deviceScaleFactorTime = now
	return ratio
}

func (m *Monitor) Size() (int, int) {
	return screen.Get("width").Int(), screen.Get("height").Int()
}

func (u *UserInterface) AppendMonitors(mons []*Monitor) []*Monitor {
	return append(mons, theMonitor)
}

func (u *UserInterface) Monitor() *Monitor {
	return theMonitor
}

func (u *UserInterface) updateWindowImagesIfNeeded() error {
	return nil
}

func IsScreenTransparentAvailable() bool {
	return true
}

func dipToNativePixels(x float64, scale float64) float64 {
	return x
}

func (u *UserInterface) RunOnMainThread(f func()) {
	f()
}
