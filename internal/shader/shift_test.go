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

// TestCompileShortCircuitIntDivMod checks that && and || lower to short-circuiting if-statements across
// all backends (including DirectX/HLSL, where && and || can evaluate both sides), keeping right-hand
// operands such as array bounds-checked reads and lowered integer operations inside the guarded branch.
func TestCompileShortCircuitIntDivMod(t *testing.T) {
	cases := []struct {
		name string
		cond string
	}{
		{"&& divisor", "i >= 0 && i < len(a) && 8/a[i] > 0"},
		{"|| divisor", "i < 0 || i >= len(a) || 8/a[i] > 0"},
		{"&& dividend", "i >= 0 && i < len(a) && a[i]/N > 0"},
		{"&& const divisor", "i >= 0 && i < len(a) && a[i]/2 > 0"},
		{"|| const divisor", "i < 0 || i >= len(a) || a[i]/2 > 0"},
		{"&& index only", "i >= 0 && i < len(a) && a[i] > 0"},
		{"&& call", "i >= 0 && i < len(a) && f(a[i]) > 0"},
		{"nested && ||", "(i >= 0 && i < len(a) && 8/a[i] > 0) || (i >= 1 && i < len(a) && 8/a[i] < 0)"},
		{"false && rhs", "false && a[i]/2 > 0"},
		{"true || rhs", "true || a[i]/2 > 0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := fmt.Sprintf(`//kage:unit pixels

package main

var N int

func f(v int) int {
	return v + 1
}

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
	a := [4]int{1, 2, 3, 4}
	i := int(src0Pos.x)
	if %s {
		return vec4(1)
	}
	return vec4(0)
}`, c.cond)
			_, outputs := compileShaderBackends(t, src)
			for _, o := range outputs {
				if strings.Contains(o.shader, "&&") || strings.Contains(o.shader, "||") {
					t.Errorf("%s must lower && and || to if-statements, but got:\n%s", o.name, o.shader)
				}
				ifIdx := strings.Index(o.shader, "if (")
				readIdx := strings.Index(o.shader, "[l")
				if ifIdx < 0 || readIdx < 0 || readIdx < ifIdx {
					t.Errorf("%s must evaluate a[i] inside the short-circuited if, but got:\n%s", o.name, o.shader)
				}
			}
		})
	}

	t.Run("constant && and || still fold", func(t *testing.T) {
		src := `//kage:unit pixels

package main

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
	const ok = (1 < 2 && 3 < 4) || false
	if ok {
		return vec4(1)
	}
	return vec4(0)
}`
		_, outputs := compileShaderBackends(t, src)
		for _, o := range outputs {
			if strings.Contains(o.shader, "&&") || strings.Contains(o.shader, "||") {
				t.Errorf("%s must constant-fold && and ||, but got:\n%s", o.name, o.shader)
			}
		}
	})

	t.Run("overflow inside short-circuited rhs still errors", func(t *testing.T) {
		src := `//kage:unit pixels

package main

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
	a := [4]int{1, 2, 3, 4}
	i := int(src0Pos.x)
	if i >= 0 && (1<<40)/a[i] > 0 {
		return vec4(1)
	}
	return vec4(0)
}`
		if _, err := graphics.CompileShader([]byte(src)); err == nil {
			t.Errorf("Compile must fail on overflowing constant inside short-circuited rhs")
		}
	})

	t.Run("overflow inside non-stmt short-circuited rhs still errors", func(t *testing.T) {
		src := `//kage:unit pixels

package main

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
	a := [4]int{1, 2, 3, 4}
	i := int(src0Pos.x)
	if i >= 0 && (a[i]+(1<<40))/2 > 0 {
		return vec4(1)
	}
	return vec4(0)
}`
		if _, err := graphics.CompileShader([]byte(src)); err == nil {
			t.Errorf("Compile must fail on overflowing constant inside short-circuited rhs")
		}
	})
}

// TestCompileConstShiftChecksDiscardedOperand checks that a left shift by an out-of-range constant, whose
// left-hand side is discarded by the lowering, still rejects an integer constant that does not fit in an int
// in that operand. The statement-level range check never sees a discarded operand (#4119).
func TestCompileConstShiftChecksDiscardedOperand(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"define", "r := (X + (1 << 40)) << 40"},
		{"assign", "r := X; r = (X + (1 << 40)) << 40"},
		{"decimal literal", "r := (X * 1099511627776) << 40"},
		{"nested divisor", "r := X / ((X + (1 << 40)) << 40)"},
		{"nested operand", "r := ((X + (1 << 40)) << 40) << 1"},
		{"nested op-assign", "r := X; r <<= (X + (1 << 40)) << 40"},
		// The operand is kept in a temporary, so its statements are checked as before.
		{"evaluated operand", "r := (f() + (1 << 40)) << 40"},
		// A right shift keeps its operand.
		{"right shift", "r := (X + (1 << 40)) >> 40"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := fmt.Sprintf(`//kage:unit pixels

package main

var X int

func f() int {
	return 7
}

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
	%s
	return vec4(float(r))
}`, c.body)
			_, err := graphics.CompileShader([]byte(src))
			if err == nil || !strings.Contains(err.Error(), "constant 1099511627776 overflows int") {
				t.Errorf("Compile must reject the overflowing constant in the shifted operand, but got %v", err)
			}
		})
	}

	t.Run("in-range operand is still folded", func(t *testing.T) {
		src := `//kage:unit pixels

package main

var X int

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
	r := (X + 1) << 40
	s := X
	s <<= 40
	return vec4(float(r + s))
}`
		if _, err := graphics.CompileShader([]byte(src)); err != nil {
			t.Errorf("Compile must succeed but returned %v", err)
		}
	})
}

// TestCompileDerivativeBeforeLoweredGuard checks that derivatives in the left-hand side of a
// lowered division, remainder, or shift are evaluated before the generated selection condition.
func TestCompileDerivativeBeforeLoweredGuard(t *testing.T) {
	cases := []struct {
		name      string
		expr      string
		derivName map[string]string
	}{
		{
			name:      "dfdx / runtime",
			expr:      "int(dfdx(src0Pos.x * 4)) / int(dstPos.x)",
			derivName: map[string]string{"GLSL": "dFdx(", "HLSL": "ddx(", "Metal": "dfdx("},
		},
		{
			name:      "dfdy % runtime",
			expr:      "int(dfdy(src0Pos.y * 4)) % int(dstPos.x)",
			derivName: map[string]string{"GLSL": "dFdy(", "HLSL": "ddy(", "Metal": "dfdy("},
		},
		{
			name:      "fwidth << runtime",
			expr:      "int(fwidth(src0Pos.x)) << N",
			derivName: map[string]string{"GLSL": "fwidth(", "HLSL": "fwidth(", "Metal": "fwidth("},
		},
		{
			name:      "dfdx << 40",
			expr:      "int(dfdx(src0Pos.x * 4)) << 40",
			derivName: map[string]string{"GLSL": "dFdx(", "HLSL": "ddx(", "Metal": "dfdx("},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := fmt.Sprintf(`//kage:unit pixels

package main

var N int

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
	r := %s
	return vec4(float(r))
}`, c.expr)
			_, outputs := compileShaderBackends(t, src)
			for _, o := range outputs {
				dName := c.derivName[o.name]
				dIdx := strings.Index(o.shader, dName)
				if dIdx < 0 {
					t.Errorf("%s must contain %s, but got:\n%s", o.name, dName, o.shader)
					continue
				}
				if selIdx := strings.Index(o.shader, " ? "); selIdx >= 0 && dIdx > selIdx {
					t.Errorf("%s must evaluate %s before ?:, but got:\n%s", o.name, dName, o.shader)
				}
			}
		})
	}
}

// TestCompileLoweredShiftRemainsRuntime checks that a shift lowered to zero preserves its
// runtime status so an enclosing division follows the runtime zero-divisor rule.
func TestCompileLoweredShiftRemainsRuntime(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"div by shifted uniform", "r := X / (X << 40)"},
		{"rem by shifted uniform", "r := X % (X << 40)"},
		{"div-assign by shifted uniform", "r := X; r /= (X << 40)"},
		{"shift by shifted uniform", "r := 1 << (X << 40)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := fmt.Sprintf(`//kage:unit pixels

package main

var X int

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
	%s
	return vec4(float(r))
}`, c.body)
			_, outputs := compileShaderBackends(t, src)
			for _, o := range outputs {
				if !strings.Contains(o.shader, " ? ") {
					t.Errorf("%s must lower enclosing operation as runtime, but got:\n%s", o.name, o.shader)
				}
			}
		})
	}

	t.Run("shifted uniform is not a constant", func(t *testing.T) {
		src := `//kage:unit pixels

package main

var X int

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
	const c = X << 40
	return vec4(float(c))
}`
		if _, err := graphics.CompileShader([]byte(src)); err == nil {
			t.Errorf("Compile must reject X << 40 in a const declaration")
		}
	})
}
