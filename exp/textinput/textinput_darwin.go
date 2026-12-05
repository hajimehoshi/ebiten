// Copyright 2023 The Ebitengine Authors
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

//go:build !ios

package textinput

import (
	"image"
	"math"
	"structs"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego/cstrings"
	"github.com/ebitengine/purego/objc"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/internal/hook"
	"github.com/hajimehoshi/ebiten/v2/internal/objcutil"
	"github.com/hajimehoshi/ebiten/v2/internal/ui"
)

type textInputImpl struct {
	events *textInputEvents

	// marked reports whether the last text the IME reported was marked text
	// rather than a commit, so that the IME may still hold a composition.
	// Accessed on the main thread only.
	marked bool

	// handlingKeyDown reports whether the text input client is handling a
	// key-down event. Accessed on the main thread only.
	handlingKeyDown bool

	// heldCommit is a commit the IME reported while the key-down event is
	// handled, held until the IME has finished with the key, or nil.
	// Accessed on the main thread only.
	heldCommit *textInputState

	// discardNeeded reports whether the IME can still hold marked text for a
	// session that ended without the IME committing, to be discarded when the
	// next session starts. Written on both the game thread and the main
	// thread, read on the main thread.
	discardNeeded atomic.Bool

	// clientFocused reports whether a session made the text input client the
	// first responder and it has not resigned since. Written on the main
	// thread, read on the game thread.
	clientFocused atomic.Bool

	// closedTicks counts consecutive ticks without an active session while the
	// client is focused; see releaseClientIfIdle. Accessed on the game thread
	// only.
	closedTicks int
}

func init() {
	hook.AppendHookOnBeforeUpdate(func() error {
		theTextInputImpl.releaseClientIfIdle()
		return nil
	})
}

// markIMEDiscardNeeded is called on the game thread.
func (t *textInputImpl) markIMEDiscardNeeded() {
	t.discardNeeded.Store(true)
}

// releaseClientIfIdle gives the first responder back to the content view once
// the caller stops inputting text, so that text typed without a session does
// not reach the next one (#4100).
//
// releaseClientIfIdle is called on the game thread before Update.
func (t *textInputImpl) releaseClientIfIdle() {
	if !t.clientFocused.Load() {
		t.closedTicks = 0
		return
	}
	// A commit closes the event channel while the session stays active until
	// the caller drains it, so the active session, not the channel, tells
	// whether the caller is inputting text.
	if t.events.getActiveSession() != nil {
		t.closedTicks = 0
		return
	}
	t.closedTicks++
	// This runs before Update, where text inputting reopens. Finishing text
	// inputting in one tick and reopening it in the next leaves one tick
	// closed, so two mean the caller stopped.
	if t.closedTicks < 2 {
		return
	}
	t.closedTicks = 0
	ebiten.RunOnMainThread(t.releaseClient)
}

// releaseClient discards the IME's composition and makes the content view the
// first responder again, so that keys typed without a session no longer reach
// the text input client.
//
// releaseClient must be called on the main thread.
func (t *textInputImpl) releaseClient() {
	tc := theTextInputClient
	window := objc.ID(ui.Get().CocoaWindowOnMainThread())
	// The first responder may have moved elsewhere, which is not to be taken
	// from it.
	if tc == 0 || window == 0 || window.Send(sel_firstResponder) != tc {
		t.clientFocused.Store(false)
		return
	}

	if t.marked {
		if ctx := tc.Send(sel_inputContext); ctx != 0 {
			ctx.Send(sel_discardMarkedText)
		}
		t.marked = false
	}
	// Resigning clears clientFocused. Should the client keep the first
	// responder, the flag stays set and the next idle ticks try again.
	window.Send(sel_makeFirstResponder, window.Send(sel_contentView))

	// Discarding the composition or resigning can make the IME report text
	// synchronously, and the states queued so far are for a caller that has
	// stopped inputting text.
	t.events.clearQueue()
}

func (t *textInputImpl) Start(bounds image.Rectangle, _, _ string) (<-chan textInputState, func()) {
	bounds = caretBoundsInClientNativePixels(bounds)
	var ch <-chan textInputState
	var end func()
	ebiten.RunOnMainThread(func() {
		ch, end = t.start(bounds)
	})
	return ch, end
}

// updateMarkedText reports the IME's marked text.
func (t *textInputImpl) updateMarkedText(text string, startInBytes, endInBytes int) {
	// Clearing marked text when there is none changes nothing, and reporting
	// it would mark the key as consumed by the IME.
	if text == "" && !t.marked {
		return
	}
	t.update(text, startInBytes, endInBytes, noReplacement, noReplacement, commitNone)
}

func (t *textInputImpl) update(text string, startInBytes, endInBytes int, replacementStartInBytes, replacementEndInBytes int, kind commitKind) {
	// A held commit precedes this state, as the IME reported it first.
	t.releaseHeldCommit()

	t.marked = !kind.committed() && text != ""
	state := textInputState{
		Text:                             text,
		CompositionSelectionStartInBytes: startInBytes,
		CompositionSelectionEndInBytes:   endInBytes,
		ReplacementStartInBytes:          replacementStartInBytes,
		ReplacementEndInBytes:            replacementEndInBytes,
		CommitKind:                       kind,
	}
	if kind.committed() && t.handlingKeyDown {
		// Whether the key passes through is known only after the IME has
		// finished with it: an IME that commits and then passes the key on
		// sends the key's command to doCommandBySelector: (e.g. Return in
		// Vietnamese or Korean input).
		t.heldCommit = &state
		return
	}
	t.deliver(state)
}

func (t *textInputImpl) deliver(state textInputState) {
	t.events.send(state)
	if state.CommitKind.committed() {
		t.endIfNeeded()
	}
}

// releaseHeldCommit delivers the held commit, if any.
func (t *textInputImpl) releaseHeldCommit() {
	if t.heldCommit == nil {
		return
	}
	state := *t.heldCommit
	t.heldCommit = nil
	t.deliver(state)
}

// passKeyThrough records that the IME passed the key being handled on to the
// application, so that a commit the key produced lets the key pass through.
func (t *textInputImpl) passKeyThrough() {
	if t.heldCommit == nil {
		return
	}
	t.heldCommit.CommitKind = commitWithPassthroughKey
	t.releaseHeldCommit()
}

func (t *textInputImpl) beginKeyDown() {
	t.handlingKeyDown = true
}

func (t *textInputImpl) endKeyDown() {
	t.handlingKeyDown = false
	t.releaseHeldCommit()
}

func (t *textInputImpl) endIfNeeded() {
	t.events.end()
}

var (
	sel_addSubview           = objc.RegisterName("addSubview:")
	sel_alloc                = objc.RegisterName("alloc")
	sel_contentView          = objc.RegisterName("contentView")
	sel_convertRectToScreen  = objc.RegisterName("convertRectToScreen:")
	sel_frame                = objc.RegisterName("frame")
	sel_init                 = objc.RegisterName("init")
	sel_firstResponder       = objc.RegisterName("firstResponder")
	sel_makeFirstResponder   = objc.RegisterName("makeFirstResponder:")
	sel_setFrame             = objc.RegisterName("setFrame:")
	sel_window               = objc.RegisterName("window")
	sel_string               = objc.RegisterName("string")
	sel_length               = objc.RegisterName("length")
	sel_characterAtIndex     = objc.RegisterName("characterAtIndex:")
	sel_resignFirstResponder = objc.RegisterName("resignFirstResponder")
	sel_isKindOfClass        = objc.RegisterName("isKindOfClass:")
	sel_array                = objc.RegisterName("array")
	sel_inputContext         = objc.RegisterName("inputContext")
	sel_discardMarkedText    = objc.RegisterName("discardMarkedText")
	sel_keyDown              = objc.RegisterName("keyDown:")
	sel_noop                 = objc.RegisterName("noop:")

	class_NSArray            = objc.GetClass("NSArray")
	class_NSView             = objc.GetClass("NSView")
	class_NSAttributedString = objc.GetClass("NSAttributedString")
)

var theTextInputClient objc.ID

func getTextInputClient() objc.ID {
	if theTextInputClient == 0 {
		class := objc.ID(class_EbitengineTextInputClient)
		theTextInputClient = class.Send(sel_alloc).Send(sel_init)
	}
	return theTextInputClient
}

const nsNotFound = uint(math.MaxInt)

type nsPoint struct {
	_ structs.HostLayout
	x float64
	y float64
}

type nsSize struct {
	_      structs.HostLayout
	width  float64
	height float64
}

type nsRect struct {
	_      structs.HostLayout
	origin nsPoint
	size   nsSize
}

type nsRange struct {
	_        structs.HostLayout
	location uint
	length   uint
}

func (t *textInputImpl) start(bounds image.Rectangle) (<-chan textInputState, func()) {
	t.endIfNeeded()

	// The window can still be hidden until the first frame is presented (#2875, #4098).
	window := objc.ID(ui.Get().CocoaWindowOnMainThread())
	if window == 0 {
		return nil, nil
	}
	tc := getTextInputClient()
	contentView := window.Send(sel_contentView)
	contentView.Send(sel_addSubview, tc)
	window.Send(sel_makeFirstResponder, tc)
	t.clientFocused.Store(window.Send(sel_firstResponder) == tc)

	// Discard marked text left over from a session that ended without the IME
	// committing. The text input client is shared, so otherwise a previously
	// focused field's uncommitted composition would continue into this session
	// (#3463).
	//
	// Marked text alone does not tell that: a key that commits a composition
	// can start the next one in the same key-down, after the commit ended the
	// session. That composition is for this session (#4106).
	if t.discardNeeded.CompareAndSwap(true, false) {
		if t.marked {
			if ctx := tc.Send(sel_inputContext); ctx != 0 {
				ctx.Send(sel_discardMarkedText)
			}
			t.marked = false
		}

		// The queued composition states describe the discarded marked text,
		// and replaying them would show a composition the IME no longer holds.
		// A queued commit is text the IME delivered since the previous session
		// ended, which the next session takes over.
		t.events.dropQueuedCompositions()
	}

	r := objc.Send[nsRect](contentView, sel_frame)
	// The Y direction is upward in the Cocoa coordinate system.
	y := int(r.size.height) - bounds.Max.Y
	// X is shifted a little bit, especially for the accent popup.
	bounds = bounds.Add(image.Pt(6, 0))
	tc.Send(sel_setFrame, nsRect{
		origin: nsPoint{x: float64(bounds.Min.X), y: float64(y)},
		size:   nsSize{width: float64(bounds.Dx()), height: float64(bounds.Dy())},
	})

	return t.events.start()
}

var class_EbitengineTextInputClient objc.Class

func init() {
	var err error
	class_EbitengineTextInputClient, err = objc.RegisterClass(
		"EbitengineTextInputClient",
		class_NSView,
		[]*objc.Protocol{objc.GetProtocol("NSTextInputClient")},
		nil,
		[]objc.MethodDef{
			{
				Cmd: objc.RegisterName("hasMarkedText"),
				Fn:  hasMarkedText,
			},
			{
				Cmd: objc.RegisterName("markedRange"),
				Fn:  markedRange,
			},
			{
				Cmd: objc.RegisterName("selectedRange"),
				Fn:  selectedRange,
			},
			{
				Cmd: objc.RegisterName("setMarkedText:selectedRange:replacementRange:"),
				Fn:  setMarkedText,
			},
			{
				Cmd: objc.RegisterName("unmarkText"),
				Fn:  unmarkText,
			},
			{
				Cmd: objc.RegisterName("validAttributesForMarkedText"),
				Fn:  validAttributesForMarkedText,
			},
			{
				Cmd: objc.RegisterName("attributedSubstringForProposedRange:actualRange:"),
				Fn:  attributedSubstringForProposedRange,
			},
			{
				Cmd: objc.RegisterName("insertText:replacementRange:"),
				Fn:  insertText,
			},
			{
				Cmd: objc.RegisterName("characterIndexForPoint:"),
				Fn:  characterIndexForPoint,
			},
			{
				Cmd: objc.RegisterName("firstRectForCharacterRange:actualRange:"),
				Fn:  firstRectForCharacterRange,
			},
			{
				Cmd: objc.RegisterName("doCommandBySelector:"),
				Fn:  doCommandBySelector,
			},
			{
				Cmd: sel_keyDown,
				Fn:  keyDown,
			},
			{
				Cmd: sel_resignFirstResponder,
				Fn:  resignFirstResponder,
			},
		},
	)
	if err != nil {
		panic(err)
	}
}

// lineView captures the IME-visible text as a single line: the session's
// surrounding text with the marked text spliced in at the caret. All UTF-16
// offsets that cross the NSTextInputClient boundary are positions within this
// view, and all byte offsets are positions in the joined
// TextBeforeCaret+TextAfterCaret buffer, where the caret is at len(prefix).
type lineView struct {
	prefix string // TextBeforeCaret
	marked string // the composition text
	suffix string // TextAfterCaret

	prefixLenInUTF16 int
	markedLenInUTF16 int
}

// newLineView builds a lineView for the active session.
func newLineView(s *session) lineView {
	composition := s.loadComposition().text
	prefix := s.textBeforeCaret
	suffix := s.textAfterCaret
	return lineView{
		prefix:           prefix,
		marked:           composition,
		suffix:           suffix,
		prefixLenInUTF16: convertByteCountToUTF16Count(prefix, len(prefix)),
		markedLenInUTF16: convertByteCountToUTF16Count(composition, len(composition)),
	}
}

// caretInBytes returns the caret position in the joined buffer.
func (v *lineView) caretInBytes() int {
	return len(v.prefix)
}

// withIMEView calls fn with a lineView for the active session, and reports
// whether there is one.
//
// Reads are race-free: getActiveSession takes activeSessionM, and lineView is
// built from immutable-after-publish session fields and the compositionM-
// guarded composition snapshot. There is, however, a brief staleness window:
// when the platform forcibly tears down the channel (e.g. resignFirstResponder),
// the Go-side activeSession pointer is cleared lazily, only when the user's
// next Update observes the channel close. Between teardown and that Update,
// withIMEView returns the session's last-seen composition. The IME sees
// stale-but-valid data; it gets overwritten on the next event.
func withIMEView(fn func(v lineView)) bool {
	s := theTextInput.events.getActiveSession()
	if s == nil {
		return false
	}
	fn(newLineView(s))
	return true
}

func utf16ToByteWithin(s string, utf16Pos int) int {
	if utf16Pos <= 0 {
		return 0
	}
	b := convertUTF16CountToByteCount(s, utf16Pos)
	if b < 0 {
		return len(s)
	}
	return b
}

// utf16PosToTextByte converts a UTF-16 position in the lineView's content
// (prefix + marked + suffix) to a byte offset in the joined buffer.
// Positions in the prefix region map to bytes [0, caret); positions in the
// suffix region map to [caret, len(prefix)+len(suffix)). Positions strictly
// inside the marked region have no underlying byte and return -1; the caller
// should resolve such positions to the caret.
func (v *lineView) utf16PosToTextByte(utf16Pos int) int {
	if utf16Pos <= v.prefixLenInUTF16 {
		return utf16ToByteWithin(v.prefix, utf16Pos)
	}
	if utf16Pos < v.prefixLenInUTF16+v.markedLenInUTF16 {
		return -1
	}
	// utf16Pos is at or past the marked region's right edge, so the matching
	// byte is in the suffix. The suffix begins at view UTF-16 offset
	// prefixLen+markedLen and at the caret byte.
	suffixUTF16Pos := utf16Pos - v.prefixLenInUTF16 - v.markedLenInUTF16
	return v.caretInBytes() + utf16ToByteWithin(v.suffix, suffixUTF16Pos)
}

func hasMarkedText(_ objc.ID, _ objc.SEL) bool {
	var has bool
	withIMEView(func(v lineView) {
		has = len(v.marked) > 0
	})
	return has
}

func markedRange(_ objc.ID, _ objc.SEL) nsRange {
	r := nsRange{location: nsNotFound, length: 0}
	withIMEView(func(v lineView) {
		if len(v.marked) == 0 {
			return
		}
		r = nsRange{location: uint(v.prefixLenInUTF16), length: uint(v.markedLenInUTF16)}
	})
	return r
}

func selectedRange(_ objc.ID, _ objc.SEL) nsRange {
	r := nsRange{location: nsNotFound, length: 0}
	withIMEView(func(v lineView) {
		// During composition the caret sits at the start of the marked region.
		// Without composition, the caret is at the same boundary. macOS rarely
		// consults this when no composition is active.
		r = nsRange{location: uint(v.prefixLenInUTF16), length: 0}
	})
	return r
}

func setMarkedText(_ objc.ID, _ objc.SEL, str objc.ID, selectedRange nsRange, replacementRange nsRange) {
	// selectionStart's origin is the beginning of the inserted text.
	// replaceStart's origin is also the beginning of the inserted text (= the marked text in the current implementation).
	// As the text argument already represents the complete marked text, it seems fine to ignore the replaceStart and replaceLen arguments.
	//
	// https://developer.apple.com/documentation/appkit/nstextinputclient/setmarkedtext(_:selectedrange:replacementrange:)?language=objc

	if str.Send(sel_isKindOfClass, objc.ID(class_NSAttributedString)) != 0 {
		str = str.Send(sel_string)
	}

	t := cstrings.NSStringToString(str)

	startInBytes := convertUTF16CountToByteCount(t, int(selectedRange.location))
	endInBytes := convertUTF16CountToByteCount(t, int(selectedRange.location+selectedRange.length))
	theTextInputImpl.updateMarkedText(t, startInBytes, endInBytes)
}

func unmarkText(_ objc.ID, _ objc.SEL) {
	// Do nothing
}

func validAttributesForMarkedText(_ objc.ID, _ objc.SEL) objc.ID {
	return objc.ID(class_NSArray).Send(sel_array)
}

func attributedSubstringForProposedRange(_ objc.ID, _ objc.SEL, _ nsRange, _ unsafe.Pointer) objc.ID {
	return 0 // nil
}

func insertText(_ objc.ID, _ objc.SEL, str objc.ID, replacementRange nsRange) {
	if str.Send(sel_isKindOfClass, objc.ID(class_NSAttributedString)) != 0 {
		str = str.Send(sel_string)
	}

	if str.Send(sel_length) == 1 {
		// The IME passes the key on as its control character: a C0 control or
		// DEL (Forward Delete). C1 controls such as U+0085 (NEXT LINE) are text.
		if c := str.Send(sel_characterAtIndex, 0); c < 0x20 || c == 0x7f {
			theTextInputImpl.passKeyThrough()
			return
		}
	}

	// replaceStart's origin is the beginning of the current text.
	//
	// https://developer.apple.com/documentation/appkit/nstextinputclient/inserttext(_:replacementrange:)?language=objc

	t := cstrings.NSStringToString(str)

	replStartInBytes, replEndInBytes := noReplacement, noReplacement
	withIMEView(func(v lineView) {
		if replacementRange.location >= nsNotFound {
			return
		}
		startUTF16 := int(replacementRange.location)
		endUTF16 := int(replacementRange.location + replacementRange.length)
		// A range overlapping the marked region expands to cover the whole
		// region: the marked text is not present in the underlying buffer,
		// so both of its boundaries are the caret.
		if b := v.utf16PosToTextByte(startUTF16); b >= 0 {
			replStartInBytes = b
		} else {
			replStartInBytes = v.caretInBytes()
		}
		if b := v.utf16PosToTextByte(endUTF16); b >= 0 {
			replEndInBytes = b
		} else {
			replEndInBytes = v.caretInBytes()
		}
	})
	theTextInputImpl.update(t, 0, len(t), replStartInBytes, replEndInBytes, commitRegular)
}

func characterIndexForPoint(_ objc.ID, _ objc.SEL, _ nsPoint) uint64 {
	return 0
}

func firstRectForCharacterRange(self objc.ID, _ objc.SEL, rang nsRange, actualRange *nsRange) nsRect {
	if actualRange != nil {
		withIMEView(func(v lineView) {
			actualRange.location = uint(v.prefixLenInUTF16)
			// 0 seems to work correctly.
			// See https://developer.apple.com/documentation/appkit/nstextinputclient/firstrect(forcharacterrange:actualrange:)?language=objc
			// > If the length of aRange is 0 (as it would be if there is nothing selected at the insertion point),
			// > the rectangle coincides with the insertion point, and its width is 0.
			actualRange.length = 0
		})
	}

	window := self.Send(sel_window)
	frame := objc.Send[nsRect](self, sel_frame)
	return objc.Send[nsRect](window, sel_convertRectToScreen, frame)
}

func doCommandBySelector(_ objc.ID, _ objc.SEL, selector objc.SEL) {
	// noop: is the command of a key bound to nothing, which gives the
	// application nothing to act on.
	if selector == sel_noop {
		return
	}
	theTextInputImpl.passKeyThrough()
}

func keyDown(self objc.ID, cmd objc.SEL, event objc.ID) {
	// The superclass hands the event to the next responder, the content view,
	// which reports the key press and passes the event to the IME.
	theTextInputImpl.beginKeyDown()
	defer theTextInputImpl.endKeyDown()
	objcutil.SendSuper[struct{}](self, class_EbitengineTextInputClient, cmd, event)
}

func resignFirstResponder(self objc.ID, cmd objc.SEL) bool {
	theTextInputImpl.endIfNeeded()
	ok := objcutil.SendSuper[bool](self, class_EbitengineTextInputClient, cmd)
	// This ended the session without the IME committing, so the marked text the
	// IME still holds is not for the next session.
	if theTextInputImpl.marked {
		theTextInputImpl.discardNeeded.Store(true)
	}
	// A client that keeps the first responder stays focused, so that releasing
	// it is tried again.
	if ok {
		theTextInputImpl.clientFocused.Store(false)
	}
	return ok
}
