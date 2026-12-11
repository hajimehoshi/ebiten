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

package shader_test

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hajimehoshi/ebiten/v2/internal/graphics"
	"github.com/hajimehoshi/ebiten/v2/internal/shaderir"
	"github.com/hajimehoshi/ebiten/v2/internal/shaderir/glsl"
	"github.com/hajimehoshi/ebiten/v2/internal/shaderir/hlsl"
	"github.com/hajimehoshi/ebiten/v2/internal/shaderir/msl"
)

// constShiftRe matches a shift whose count is a constant literal, e.g. "(l0) << (40)".
var constShiftRe = regexp.MustCompile(`(<<|>>)=?\s*\(?\s*(\d+)\b`)

// uniformShiftRe matches a shift whose count is a bare uniform variable, e.g. "<< (U7)" or
// ">> (uniforms.U7)", i.e. a count that no clamp has been applied to.
var uniformShiftRe = regexp.MustCompile(`(<<|>>)=?\s*\(\s*(?:uniforms\.)?U\d+\s*\)`)

// outOfRangeShiftLines returns the lines of shader that shift by a constant count of 32 or more, or by
// a bare uniform count. Such a shift is undefined in the shading languages: Metal keeps only the low
// 5 bits of the count while GLSL gives 0, so the backends disagree on the result (#3791).
func outOfRangeShiftLines(shader string) []string {
	var lines []string
	for _, line := range strings.Split(shader, "\n") {
		for _, m := range constShiftRe.FindAllStringSubmatch(line, -1) {
			if n, _ := strconv.Atoi(m[2]); n >= 32 {
				lines = append(lines, line)
				break
			}
		}
		if uniformShiftRe.MatchString(line) {
			lines = append(lines, line)
		}
	}
	return lines
}

type backendOutput struct {
	name   string
	shader string
}

func compileShaderBackends(t *testing.T, src string) (*shaderir.Program, []backendOutput) {
	t.Helper()
	s, err := graphics.CompileShader([]byte(src))
	if err != nil {
		t.Fatalf("Compile must succeed but returned %v", err)
	}
	_, fs := glsl.Compile(s, glsl.GLSLVersionDefault, -1)
	_, ps, _, _ := hlsl.Compile(s)
	return s, []backendOutput{
		{"GLSL", fs},
		{"HLSL", ps},
		{"Metal", msl.Compile(s)},
	}
}

// scalarIntSwizzles returns the component accesses on scalar int variables in the entry points of p, e.g.
// "(l4).x" where l4 is an int. Such an access is a compile error in every shading language, and the front end
// never produces one from a source program, so a lowered expression must not contain one either.
func scalarIntSwizzles(p *shaderir.Program) []string {
	var found []string
	var visitBlock func(topBlock, block *shaderir.Block)
	var visitExpr func(topBlock, block *shaderir.Block, e shaderir.Expr)
	visitExpr = func(topBlock, block *shaderir.Block, e shaderir.Expr) {
		if e.Type == shaderir.FieldSelector && len(e.Exprs) == 2 && e.Exprs[0].Type == shaderir.LocalVariable &&
			p.LocalVariableType(topBlock, block, e.Exprs[0].Index).Main == shaderir.Int {
			found = append(found, fmt.Sprintf("(l%d).%s", e.Exprs[0].Index, e.Exprs[1].Swizzling))
		}
		for _, sub := range e.Exprs {
			visitExpr(topBlock, block, sub)
		}
	}
	visitBlock = func(topBlock, block *shaderir.Block) {
		for i := range block.Stmts {
			s := &block.Stmts[i]
			for _, e := range s.Exprs {
				visitExpr(topBlock, block, e)
			}
			for _, b := range s.Blocks {
				visitBlock(topBlock, b)
			}
		}
	}
	for _, topBlock := range []*shaderir.Block{p.VertexFunc.Block, p.FragmentFunc.Block} {
		if topBlock != nil {
			visitBlock(topBlock, topBlock)
		}
	}
	return found
}

// TestCompileOutOfRangeShiftCount checks that the front end does not hand a shift by a count of 32 or
// more to the backends as-is, whether the count is a constant or a uniform (#3791).
func TestCompileOutOfRangeShiftCount(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"int << 40", "r := x << 40"},
		{"int >> 40", "r := x >> 40"},
		{"int <<= 40", "r := x; r <<= 40"},
		{"int >>= 40", "r := x; r >>= 40"},
		{"ivec2 << 40", "v := ivec2(x); w := v << 40; r := w.x"},
		{"ivec2 >> 40", "v := ivec2(x); w := v >> 40; r := w.y"},
		{"int << uniform", "r := x << N"},
		{"int >> uniform", "r := x >> N"},
		{"int <<= uniform", "r := x; r <<= N"},
		{"int >>= uniform", "r := x; r >>= N"},
		{"ivec2 << uniform", "v := ivec2(x); w := v << N; r := w.x"},
		{"ivec2 >> uniform", "v := ivec2(x); w := v >> N; r := w.y"},
		{"ivec2 << ivec2 uniform", "v := ivec2(x); w := v << ivec2(N); r := w.x"},
		{"ivec2 >> ivec2 uniform", "v := ivec2(x); w := v >> ivec2(N); r := w.y"},
		{"ivec2 <<= ivec2 uniform", "v := ivec2(x); v <<= ivec2(N); r := v.x"},
		{"ivec2 >>= ivec2 uniform", "v := ivec2(x); v >>= ivec2(N); r := v.y"},
		{"ivec3 << 40", "v := ivec3(x); w := v << 40; r := w.z"},
		{"ivec4 >> uniform", "v := ivec4(x); w := v >> N; r := w.w"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := fmt.Sprintf(`//kage:unit pixels

package main

var N int

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
	x := int(src0Pos.x)
	%s
	return vec4(float(r))
}`, c.body)
			_, outputs := compileShaderBackends(t, src)
			for _, o := range outputs {
				if lines := outOfRangeShiftLines(o.shader); len(lines) > 0 {
					t.Errorf("%s must not contain a shift by a count of 32 or more or by an unclamped uniform, but got:\n%s", o.name, strings.Join(lines, "\n"))
				}
			}
		})
	}
}

// TestCompileRuntimeIntDivMod checks that runtime integer division and remainder are guarded against zero
// across backends, while float division is left unguarded (#3791).
func TestCompileRuntimeIntDivMod(t *testing.T) {
	intCases := []struct {
		name string
		body string
	}{
		{"int / uniform", "r := x / N"},
		{"int % uniform", "r := x % N"},
		{"int /= uniform", "r := x; r /= N"},
		{"int %= uniform", "r := x; r %= N"},
		{"ivec2 / uniform", "v := ivec2(x); w := v / N; r := w.x"},
		{"ivec2 % uniform", "v := ivec2(x); w := v % N; r := w.y"},
		{"ivec2 / ivec2 uniform", "v := ivec2(x); w := v / ivec2(N); r := w.x"},
		{"ivec2 % ivec2 uniform", "v := ivec2(x); w := v % ivec2(N); r := w.y"},
		// Only a division allows a scalar dividend with a vector divisor.
		{"int / ivec2", "v := ivec2(x, x+1); w := x / v; r := w.x"},
		{"int / ivec2 expression", "w := x / ivec2(x, x+1); r := w.y"},
		{"constant / ivec2", "v := ivec2(x, x+1); w := 7 / v; r := w.x"},
		{"uniform / ivec2", "v := ivec2(x, x+1); w := N / v; r := w.y"},
		{"function call / ivec2", "v := ivec2(x, x+1); w := f() / v; r := w.x"},
	}
	for _, c := range intCases {
		t.Run(c.name, func(t *testing.T) {
			src := fmt.Sprintf(`//kage:unit pixels

package main

var N int

func f() int {
	return 7
}

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
	x := int(src0Pos.x)
	%s
	return vec4(float(r))
}`, c.body)
			p, outputs := compileShaderBackends(t, src)
			// A scalar int divided by a vector shares the dividend between the components.
			if found := scalarIntSwizzles(p); len(found) > 0 {
				t.Errorf("the IR must not access a component of a scalar int, but got %v", found)
			}
			for _, o := range outputs {
				if !strings.Contains(o.shader, "== (0)") {
					t.Errorf("%s must guard integer division/remainder against zero, but got:\n%s", o.name, o.shader)
				}
			}
		})
	}

	t.Run("float / uniform untouched", func(t *testing.T) {
		src := `//kage:unit pixels

package main

var F float

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
	return vec4(src0Pos.x / F)
}`
		_, outputs := compileShaderBackends(t, src)
		for _, o := range outputs {
			if strings.Contains(o.shader, "== (0)") {
				t.Errorf("%s must not guard float division, but got:\n%s", o.name, o.shader)
			}
		}
	})
}

// TestCompileConstShiftEvaluatesLHSCall checks that a left shift by an out-of-range constant still
// evaluates a left-hand side with a user function call (#3791).
func TestCompileConstShiftEvaluatesLHSCall(t *testing.T) {
	src := `//kage:unit pixels

package main

func f() int {
	return 7
}

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
	r := f() << 40
	return vec4(float(r))
}`
	_, outputs := compileShaderBackends(t, src)
	for _, o := range outputs {
		if !strings.Contains(o.shader, "F0(") {
			t.Errorf("%s must still call F0() when shifting by >= 32, but got:\n%s", o.name, o.shader)
		}
	}
}
