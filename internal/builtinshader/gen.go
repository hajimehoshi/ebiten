// Copyright 2024 The Ebitengine Authors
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

//go:build ignore

package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"text/template"

	"github.com/hajimehoshi/ebiten/v2/internal/builtinshader"
)

func main() {
	if err := xmain(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

const license = `// Copyright 2024 The Ebitengine Authors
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
`

const note = `// The sources are generated ahead of time so that programs do not link text/template,
// which keeps the linker from removing unused methods. The templates are in gen.go.
`

// samplingTmplText is the part of a Fragment function that samples the source image at src0Pos
// into clr, with the filter and the address given as the template's data.
const samplingTmplText = `{{if eq .Filter .FilterNearest}}
{{if eq .Address .AddressUnsafe}}
	clr := imageSrc0UnsafeAt(src0Pos)
{{else if eq .Address .AddressClampToZero}}
	clr := imageSrc0At(src0Pos)
{{else if eq .Address .AddressRepeat}}
	clr := imageSrc0At(adjustSrcPosForAddressRepeat(src0Pos))
{{end}}
{{else}}
{{if eq .Filter .FilterLinear}}
	lower := src0Pos - 1/2.0
	p0 := floor(lower)
	p1 := p0 + 1
	rate := lower - p0
{{else if eq .Filter .FilterPixelated}}
	// inversedScale is the size of the region on the source image.
	// Include both screen axes so that rotating the image does not change its scale.
	dx, dy := dfdx(src0Pos), dfdy(src0Pos)
	inversedScale := vec2(length(vec2(dx.x, dy.x)), length(vec2(dx.y, dy.y)))
	// Cap the inversedScale to 1 as dfdx/dfdy is not accurate on some machines (#3182).
	inversedScale = min(inversedScale, vec2(1))
	// edge is the texel edge nearest to src0Pos.
	edge := floor(src0Pos + 1/2.0)
	p0 := edge - 1
	p1 := edge
	// When inversedScale is 0 on an axis (e.g., constant source coordinate across a primitive),
	// fall back to nearest sampling floor(src0Pos) on that axis without dividing by zero (Issue #4081).
	// Positive widths are kept as is; only a zero-width axis uses a divisor of 1.
	zeroWidth := step(inversedScale, vec2(0))
	blendRate := clamp((src0Pos - edge)/(inversedScale+zeroWidth) + 1/2.0, 0, 1)
	rate := mix(blendRate, step(edge, src0Pos), zeroWidth)
{{end}}

{{if eq .Address .AddressRepeat}}
	p0 = adjustSrcPosForAddressRepeat(p0)
	p1 = adjustSrcPosForAddressRepeat(p1)
{{end}}

{{if eq .Address .AddressUnsafe}}
	c0 := imageSrc0UnsafeAt(p0)
	c1 := imageSrc0UnsafeAt(vec2(p1.x, p0.y))
	c2 := imageSrc0UnsafeAt(vec2(p0.x, p1.y))
	c3 := imageSrc0UnsafeAt(p1)
{{else}}
	c0 := imageSrc0At(p0)
	c1 := imageSrc0At(vec2(p1.x, p0.y))
	c2 := imageSrc0At(vec2(p0.x, p1.y))
	c3 := imageSrc0At(p1)
{{end}}

	clr := mix(mix(c0, c1, rate.x), mix(c2, c3, rate.x), rate.y)
{{end}}
`

var tmpl = template.Must(template.New("tmpl").Parse(`//kage:unit pixels

package main

{{if eq .Address .AddressRepeat}}
func adjustSrcPosForAddressRepeat(p vec2) vec2 {
	origin := imageSrc0Origin()
	size := imageSrc0Size()
	return mod(p - origin, size) + origin
}
{{end}}

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
` + samplingTmplText + `
	// Apply the color scale.
	clr *= color

	return clr
}

`))

var finalScreenTmpl = template.Must(template.New("finalScreenTmpl").Parse(`//kage:unit pixels

package main

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
` + samplingTmplText + `
	// Make the pixels outside the source region transparent black. The mask is arithmetic, as
	// dfdx and dfdy are undefined in control flow that differs between neighboring pixels.
	origin := imageSrc0Origin()
	inside := step(origin, src0Pos) * (1 - step(origin+imageSrc0Size(), src0Pos))
	clr *= inside.x * inside.y

{{if .Opaque}}
	return vec4(clr.rgb, 1)
{{else}}
	return clr
{{end}}
}
`))

// tmplData is the data for the templates.
type tmplData struct {
	Filter             builtinshader.Filter
	FilterNearest      builtinshader.Filter
	FilterLinear       builtinshader.Filter
	FilterPixelated    builtinshader.Filter
	Address            builtinshader.Address
	AddressUnsafe      builtinshader.Address
	AddressClampToZero builtinshader.Address
	AddressRepeat      builtinshader.Address
}

func newTmplData(filter builtinshader.Filter, address builtinshader.Address) tmplData {
	return tmplData{
		Filter:             filter,
		FilterNearest:      builtinshader.FilterNearest,
		FilterLinear:       builtinshader.FilterLinear,
		FilterPixelated:    builtinshader.FilterPixelated,
		Address:            address,
		AddressUnsafe:      builtinshader.AddressUnsafe,
		AddressClampToZero: builtinshader.AddressClampToZero,
		AddressRepeat:      builtinshader.AddressRepeat,
	}
}

var (
	filterNames  = [builtinshader.FilterCount]string{"Nearest", "Linear", "Pixelated"}
	addressNames = [builtinshader.AddressCount]string{"Unsafe", "ClampToZero", "Repeat"}
)

// writeSource writes a constant that holds the output of t for data.
func writeSource(w *bufio.Writer, name string, t *template.Template, data any) error {
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "\n//ebitengine:shadersource\nconst %s = %q\n", name, buf.String())
	return err
}

func xmain() error {
	f, err := os.Create("defs.go")
	if err != nil {
		return err
	}
	defer f.Close()

	w := bufio.NewWriter(f)

	if _, err := w.WriteString("// Code generated by gen.go using 'go generate'. DO NOT EDIT.\n\n"); err != nil {
		return err
	}
	if _, err := w.WriteString(license); err != nil {
		return err
	}
	if _, err := w.WriteString("\n"); err != nil {
		return err
	}
	if _, err := w.WriteString(note); err != nil {
		return err
	}
	if _, err := w.WriteString("\npackage builtinshader\n"); err != nil {
		return err
	}

	var table bytes.Buffer
	table.WriteString("\nvar sources = [FilterCount][AddressCount]string{\n")
	for filter, f := range filterNames {
		fmt.Fprintf(&table, "\tFilter%s: {\n", f)
		for address, a := range addressNames {
			name := "source" + f + a
			if err := writeSource(w, name, tmpl, newTmplData(builtinshader.Filter(filter), builtinshader.Address(address))); err != nil {
				return err
			}
			fmt.Fprintf(&table, "\t\tAddress%s: %s,\n", a, name)
		}
		table.WriteString("\t},\n")
	}
	table.WriteString("}\n")

	table.WriteString("\nvar finalScreenSources = [FilterCount][2]string{\n")
	for filter, f := range filterNames {
		name := "finalScreenSource" + f
		for _, opaque := range []bool{false, true} {
			n := name
			if opaque {
				n += "Opaque"
			}
			if err := writeSource(w, n, finalScreenTmpl, struct {
				tmplData
				Opaque bool
			}{
				tmplData: newTmplData(builtinshader.Filter(filter), builtinshader.AddressUnsafe),
				Opaque:   opaque,
			}); err != nil {
				return err
			}
		}
		fmt.Fprintf(&table, "\tFilter%s: {%s, %sOpaque},\n", f, name, name)
	}
	table.WriteString("}\n")

	if _, err := w.Write(table.Bytes()); err != nil {
		return err
	}

	if err := w.Flush(); err != nil {
		return err
	}
	return nil
}
