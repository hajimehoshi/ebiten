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

package text

import (
	"errors"
	"iter"
	"slices"
	"unicode/utf8"

	"github.com/hajimehoshi/ebiten/v2/text/v2/internal/textutil"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

var _ Face = (*MultiFace)(nil)

// MultiFace is a Face that consists of multiple Face objects.
// The face in the first index is used in the highest priority, and the last the lowest priority.
//
// There is a known issue: if the writing directions of the faces don't agree, the rendering result might be messed up.
// [NewMultiFace] rejects such faces, but a face's direction can be changed after the creation (e.g. [GoTextFace.Direction]).
//
// There is another known issue: a change to a face's glyph availability after a MultiFace's creation
// (e.g. by [LimitedFace.AddUnicodeRange] or by an assignment to [GoTextFace.Source]) is not reflected.
// Configure all the faces before creating a MultiFace.
type MultiFace struct {
	faces []Face

	// splitTextCache memoizes per-text chunk decomposition. The decomposition
	// depends on the faces' hasGlyph results. The results can change even after
	// the faces' creation (e.g. by [LimitedFace.AddUnicodeRange] or by an
	// assignment to [GoTextFace.Source]), so a cached entry can be stale.
	// The access time of an entry is updated on every hit, so an entry used
	// every tick never ages out of the cache and stays stale.
	// See the MultiFace doc for the workaround.
	splitTextCache *cache[string, []textChunk]
}

// NewMultiFace creates a new MultiFace from the given faces.
//
// NewMultiFace returns an error when no faces are given, or the faces' directions don't agree.
func NewMultiFace(faces ...Face) (*MultiFace, error) {
	if len(faces) == 0 {
		return nil, errors.New("text: no faces are given at NewMultiFace")
	}

	d := faces[0].direction()
	for _, f := range faces[1:] {
		if f.direction() != d {
			return nil, errors.New("text: all the faces' directions must agree at NewMultiFace")
		}
	}

	m := &MultiFace{
		splitTextCache: newCache[string, []textChunk](32),
	}
	m.faces = make([]Face, len(faces))
	copy(m.faces, faces)
	return m, nil
}

// Metrics implements Face.
func (m *MultiFace) Metrics() Metrics {
	var mt Metrics
	for i, f := range m.faces {
		mt1 := f.Metrics()
		if i == 0 {
			// Line gaps can be negative, so start from the first face rather than zero.
			mt.HLineGap = mt1.HLineGap
			mt.VLineGap = mt1.VLineGap
		}
		mt.HLineGap = max(mt.HLineGap, mt1.HLineGap)
		mt.HAscent = max(mt.HAscent, mt1.HAscent)
		mt.HDescent = max(mt.HDescent, mt1.HDescent)
		mt.VLineGap = max(mt.VLineGap, mt1.VLineGap)
		mt.VAscent = max(mt.VAscent, mt1.VAscent)
		mt.VDescent = max(mt.VDescent, mt1.VDescent)
		mt.XHeight = max(mt.XHeight, mt1.XHeight)
		mt.CapHeight = max(mt.CapHeight, mt1.CapHeight)
	}
	return mt
}

// advanceAt implements Face.
func (m *MultiFace) advanceAt(text string, indexInBytes int) float64 {
	firstLineLen := textutil.FirstLineLen(text)
	indexInBytes = min(indexInBytes, firstLineLen)
	if indexInBytes < 0 {
		return 0
	}
	firstLine := text[:firstLineLen]
	chunks := m.splitText(firstLine)

	// The caret belongs to the chunk containing the byte at indexInBytes.
	// No chunk contains it when indexInBytes is the end of the line.
	target := slices.IndexFunc(chunks, func(c textChunk) bool {
		return indexInBytes < c.textEndIndex
	})

	// Sum the widths of the chunks laid out before the target, then add the caret
	// position within the target as its own face reports it.
	var a float64
	for i, c := range m.chunksInVisualOrder(chunks) {
		f := m.faces[c.faceIndex]
		chunk := firstLine[c.textStartIndex:c.textEndIndex]
		if i == target {
			return a + f.advanceAt(chunk, indexInBytes-c.textStartIndex)
		}
		a += f.advanceAt(chunk, len(chunk))
	}
	return a
}

// hasGlyph implements Face.
func (m *MultiFace) hasGlyph(r rune) bool {
	for _, f := range m.faces {
		if f.hasGlyph(r) {
			return true
		}
	}
	return false
}

// appendLazyGlyphsForLine implements Face.
func (m *MultiFace) appendLazyGlyphsForLine(glyphs []LazyGlyph, line string, indexOffset int, originX, originY float64, keepGlyph func(originX, originY float64) bool) []LazyGlyph {
	for _, c := range m.chunksInVisualOrder(m.splitText(line)) {
		f := m.faces[c.faceIndex]
		t := line[c.textStartIndex:c.textEndIndex]
		glyphs = f.appendLazyGlyphsForLine(glyphs, t, indexOffset+c.textStartIndex, originX, originY, keepGlyph)
		if a := f.advanceAt(t, len(t)); f.direction().isHorizontal() {
			originX += a
		} else {
			originY += a
		}
	}
	return glyphs
}

// appendVectorPathForLine implements Face.
func (m *MultiFace) appendVectorPathForLine(path *vector.Path, line string, originX, originY float64) {
	for _, c := range m.chunksInVisualOrder(m.splitText(line)) {
		f := m.faces[c.faceIndex]
		t := line[c.textStartIndex:c.textEndIndex]
		f.appendVectorPathForLine(path, t, originX, originY)
		if a := f.advanceAt(t, len(t)); f.direction().isHorizontal() {
			originX += a
		} else {
			originY += a
		}
	}
}

// direction implements Face.
func (m *MultiFace) direction() Direction {
	if len(m.faces) == 0 {
		return DirectionLeftToRight
	}
	return m.faces[0].direction()
}

// private implements Face.
func (m *MultiFace) private() {
}

type textChunk struct {
	textStartIndex int
	textEndIndex   int
	faceIndex      int
}

// chunksInVisualOrder yields the chunks with their logical indices in layout order.
// A face lays out a line from the origin toward the positive direction, so a horizontal
// right-to-left face places the logically first chunk last.
func (m *MultiFace) chunksInVisualOrder(chunks []textChunk) iter.Seq2[int, textChunk] {
	if m.direction() == DirectionRightToLeft {
		return slices.Backward(chunks)
	}
	return slices.All(chunks)
}

func (m *MultiFace) splitText(text string) []textChunk {
	return m.splitTextCache.getOrCreate(text, func() ([]textChunk, bool) {
		return m.doSplitText(text), true
	})
}

func (m *MultiFace) doSplitText(text string) []textChunk {
	var chunks []textChunk
	var chunk textChunk
	for i, r := range text {
		fi := -1
		for i, f := range m.faces {
			if !f.hasGlyph(r) && i < len(m.faces)-1 {
				continue
			}
			fi = i
			break
		}
		if fi == -1 {
			panic("text: a face was not selected correctly")
		}

		// Do not use utf8.RuneLen here, as r may be U+FFFD (replacement character)
		// when the line contains invalid UTF-8 sequences (#3284).
		_, l := utf8.DecodeRuneInString(text[i:])

		var s int
		if chunk != (textChunk{}) {
			if chunk.faceIndex == fi {
				chunk.textEndIndex += l
				continue
			}
			chunks = append(chunks, chunk)
			s = chunk.textEndIndex
		}
		chunk = textChunk{
			textStartIndex: s,
			textEndIndex:   s + l,
			faceIndex:      fi,
		}
	}
	if chunk != (textChunk{}) {
		chunks = append(chunks, chunk)
	}
	return chunks
}
