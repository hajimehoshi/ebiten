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
	"strconv"
	"testing"

	"golang.org/x/image/font/gofont/goregular"

	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

// The tick does not advance in a benchmark, so the caches keep every line, and
// a new face source is used for each batch of this many.
const glyphBenchmarkBatch = 1000

func BenchmarkGlyphsNewLine(b *testing.B) {
	var face *text.GoTextFace
	var glyphs []text.LazyGlyph
	var line int
	b.ReportAllocs()
	for b.Loop() {
		if line%glyphBenchmarkBatch == 0 {
			b.StopTimer()
			source, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
			if err != nil {
				b.Fatal(err)
			}
			face = &text.GoTextFace{Source: source, Size: 17}
			b.StartTimer()
		}
		line++
		glyphs = text.AppendLazyGlyphs(glyphs[:0], strconv.Itoa(line)+" balance overdue since March", face, nil)
	}
}
