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

package text_test

import (
	"bytes"
	"fmt"
	"math"
	"testing"

	"github.com/hajimehoshi/bitmapfont/v4"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/examples/resources/fonts"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

func TestMultiFace(t *testing.T) {
	faces := []text.Face{text.NewGoXFace(bitmapfont.Face)}
	f, err := text.NewMultiFace(faces...)
	if err != nil {
		t.Fatal(err)
	}
	img := ebiten.NewImage(30, 30)
	text.Draw(img, "Hello", f, nil)

	// Confirm that the given slice doesn't cause crash.
	faces[0] = nil
	text.Draw(img, "World", f, nil)
}

func TestMultiFaceFallback(t *testing.T) {
	enFaceSource, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if err != nil {
		t.Fatal(err)
	}
	enFace := &text.GoTextFace{
		Source: enFaceSource,
		Size:   10,
	}
	multiFace, err := text.NewMultiFace(enFace)
	if err != nil {
		t.Fatal(err)
	}

	// If all the faces in a MultiFace don't have a glyph, the last face should be used.
	str := "あ"
	got := text.AppendGlyphs(nil, str, multiFace, nil)
	want := text.AppendGlyphs(nil, str, enFace, nil)
	if len(got) != len(want) {
		t.Errorf("got: %d, want: %d", len(got), len(want))
	}
}

// Issue #3284
func TestMultiFaceAdvance(t *testing.T) {
	f := text.NewGoXFace(bitmapfont.Face)
	f1 := text.NewLimitedFace(f)
	f1.AddUnicodeRange(0x0000, 0x007F)
	f2 := text.NewLimitedFace(f)
	f2.AddUnicodeRange(0x0080, 0xFFFF)
	m, err := text.NewMultiFace(f1, f2)
	if err != nil {
		t.Fatal(err)
	}
	for _, str := range []string{
		"",
		"abc",
		"aあb",
		"\x80",
		"a\x80b",
		"a\x80\x80b",
		"a\x80b\x80",
		"a\x80b\x80c",
	} {
		t.Run(fmt.Sprintf("str=%q", str), func(t *testing.T) {
			got := text.Advance(str, m)
			want := text.Advance(str, f)
			if got != want {
				t.Errorf("got: %f, want: %f", got, want)
			}
		})
	}
}

func TestMultiFaceRightToLeft(t *testing.T) {
	const eps = 1.0 / (1 << 6)

	source, err := text.NewGoTextFaceSource(bytes.NewReader(fonts.MPlus1pRegular_ttf))
	if err != nil {
		t.Fatal(err)
	}
	single := &text.GoTextFace{
		Source:    source,
		Size:      24,
		Direction: text.DirectionRightToLeft,
	}
	first := text.NewLimitedFace(single)
	first.AddUnicodeRange('\u05d0', '\u05d2')
	multi, err := text.NewMultiFace(first, single)
	if err != nil {
		t.Fatal(err)
	}

	for _, str := range []string{
		"אבג דהו",
		"דהו אבג",
		"אבגדהו",
		"דהואבג",
		"אבג12",
		"12אבג",
		"אב12גד",
	} {
		t.Run(str, func(t *testing.T) {
			got := text.AppendGlyphs(nil, str, multi, nil)
			want := text.AppendGlyphs(nil, str, single, nil)
			if len(got) != len(want) {
				t.Fatalf("len(AppendGlyphs) = %d, want %d", len(got), len(want))
			}
			for i := range want {
				g, w := got[i], want[i]
				if g.GID != w.GID {
					t.Errorf("glyph %d: GID = %d, want %d", i, g.GID, w.GID)
				}
				if g.StartIndexInBytes != w.StartIndexInBytes || g.EndIndexInBytes != w.EndIndexInBytes {
					t.Errorf("glyph %d: index range = [%d, %d), want [%d, %d)", i, g.StartIndexInBytes, g.EndIndexInBytes, w.StartIndexInBytes, w.EndIndexInBytes)
				}
				gx := g.OriginX + g.OriginOffsetX
				wx := w.OriginX + w.OriginOffsetX
				if math.Abs(gx-wx) > eps {
					t.Errorf("glyph %d (%U): X = %v, want %v", i, []rune(str[w.StartIndexInBytes:w.EndIndexInBytes])[0], gx, wx)
				}
			}

			for i := 0; i <= len(str); i++ {
				got := text.AdvanceAt(str, i, multi)
				want := text.AdvanceAt(str, i, single)
				if math.Abs(got-want) > eps {
					t.Errorf("AdvanceAt(_, %d, _) = %v, want %v", i, got, want)
				}
			}
		})
	}
}

type lineGapGoXFace struct {
	testGoXFace
	lineGap int
}

func (f *lineGapGoXFace) Metrics() font.Metrics {
	m := f.testGoXFace.Metrics()
	m.Height = m.Ascent + m.Descent + fixed.I(f.lineGap)
	return m
}

func TestMultiFaceMetricsLineGap(t *testing.T) {
	negative5 := text.NewGoXFace(&lineGapGoXFace{lineGap: -5})
	negative2 := text.NewGoXFace(&lineGapGoXFace{lineGap: -2})
	zero := text.NewGoXFace(&lineGapGoXFace{})
	positive := text.NewGoXFace(&lineGapGoXFace{lineGap: 3})
	for _, tc := range []struct {
		name  string
		faces []text.Face
		want  float64
	}{
		{
			name:  "single negative",
			faces: []text.Face{negative5},
			want:  -5,
		},
		{
			name:  "different negative gaps",
			faces: []text.Face{negative5, negative2},
			want:  -2,
		},
		{
			name:  "different negative gaps reversed",
			faces: []text.Face{negative2, negative5},
			want:  -2,
		},
		{
			name:  "negative and zero",
			faces: []text.Face{negative5, zero},
			want:  0,
		},
		{
			name:  "zero and negative",
			faces: []text.Face{zero, negative5},
			want:  0,
		},
		{
			name:  "negative and positive",
			faces: []text.Face{negative5, positive},
			want:  3,
		},
		{
			name:  "positive and negative",
			faces: []text.Face{positive, negative5},
			want:  3,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			multi, err := text.NewMultiFace(tc.faces...)
			if err != nil {
				t.Fatal(err)
			}
			if got := multi.Metrics().HLineGap; got != tc.want {
				t.Errorf("HLineGap = %v, want %v", got, tc.want)
			}
		})
	}
}

type negativeDescentGoXFace struct {
	testGoXFace
}

func (f *negativeDescentGoXFace) Metrics() font.Metrics {
	m := f.testGoXFace.Metrics()
	m.Descent = fixed.I(-1)
	return m
}

func TestMultiFaceMetricsNegativeDescent(t *testing.T) {
	face := text.NewGoXFace(&negativeDescentGoXFace{})
	multi, err := text.NewMultiFace(face)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := multi.Metrics().HDescent, -1.0; got != want {
		t.Errorf("HDescent = %v, want %v", got, want)
	}
}
