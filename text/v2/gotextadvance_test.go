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

package text_test

import (
	"bytes"
	"math"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/goregular"

	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

// The width of a whole line must equal the sum of its glyph advances.
func TestAdvanceMatchesGlyphAdvances(t *testing.T) {
	source, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []text.Direction{text.DirectionLeftToRight, text.DirectionRightToLeft} {
		face := &text.GoTextFace{Source: source, Size: 17, Direction: dir}
		for _, s := range []string{
			"",
			"a",
			"The quick brown fox",
			"office affluent",
			"abc \u05e9\u05dc\u05d5\u05dd def",
			"\u0645\u0631\u062d\u0628\u0627 123",
			"e\u0301 trailing   ",
			strings.Repeat("a long line of words ", 300),
		} {
			var want float64
			for _, g := range text.AppendLazyGlyphs(nil, s, face, nil) {
				want += g.AdvanceX
			}
			if got := text.Advance(s, face); math.Abs(got-want) > 1e-6 {
				t.Errorf("direction %d, %.40q: Advance = %v, want %v", dir, s, got, want)
			}
		}
	}
}

// benchmarkBatch is how many new lines are measured with one face source. The
// tick does not advance in a benchmark, so the caches keep every line.
const benchmarkBatch = 1000

func BenchmarkAdvanceNewLine(b *testing.B) {
	for _, bench := range []struct {
		name   string
		suffix string
	}{
		{"short", " balance overdue"},
		{"long", strings.Repeat(" balance overdue", 16)},
	} {
		b.Run(bench.name, func(b *testing.B) {
			var face *text.GoTextFace
			var line int
			b.ReportAllocs()
			for b.Loop() {
				if line%benchmarkBatch == 0 {
					b.StopTimer()
					source, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
					if err != nil {
						b.Fatal(err)
					}
					face = &text.GoTextFace{Source: source, Size: 17}
					b.StartTimer()
				}
				line++
				text.Advance(strconv.Itoa(line)+bench.suffix, face)
			}
		})
	}
}

// A line of alternating scripts is shaped into many runs. Measuring it again
// must not take longer the more runs it has.
func BenchmarkAdvanceCachedMixedLine(b *testing.B) {
	source, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if err != nil {
		b.Fatal(err)
	}
	face := &text.GoTextFace{Source: source, Size: 17}
	for _, repeat := range []int{64, 512} {
		line := strings.Repeat("a\u65e5", repeat)
		b.Run(strconv.Itoa(repeat), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				text.AdvanceAt(line, len(line), face)
			}
		})
	}
}
