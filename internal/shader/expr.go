// Copyright 2020 The Ebiten Authors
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

package shader

import (
	"fmt"
	"go/ast"
	gconstant "go/constant"
	"go/token"
	"regexp"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ebiten/v2/internal/shaderir"
)

func canTruncateToInteger(v gconstant.Value) bool {
	return gconstant.ToInt(v).Kind() != gconstant.Unknown
}

func canTruncateToFloat(v gconstant.Value) bool {
	return gconstant.ToFloat(v).Kind() != gconstant.Unknown
}

// argumentName returns a phrase naming the i-th of the n arguments to the function fn in an error message.
func argumentName(fn string, i, n int) string {
	if n > 1 {
		return fmt.Sprintf("the %s argument to %s", ordinal(i+1), fn)
	}
	return "argument to " + fn
}

// argCountErrorPos returns the position of the first argument after the n expected ones, or the closing
// parenthesis of e if there are no more than n. argPositions holds the position of each argument of e.
func argCountErrorPos(e *ast.CallExpr, argPositions []token.Pos, n int) token.Pos {
	if len(argPositions) > n {
		return argPositions[n]
	}
	return e.Rparen
}

// maxConstShift bounds constant shifts so that folding cannot allocate an
// enormous number (e.g. 1<<(1<<40)) and exhaust memory.
const maxConstShift = 1 << 16

var textureVariableRe = regexp.MustCompile(`\A__t(\d+)\z`)

// shiftCount validates the constant shift count c of the operator op and returns it.
func (cs *compileState) shiftCount(pos token.Pos, op token.Token, c gconstant.Value) (uint, bool) {
	if c.Kind() != gconstant.Int {
		cs.addError(pos, fmt.Sprintf("unexpected %s type for: %s", c.String(), op))
		return 0, false
	}
	if gconstant.Sign(c) < 0 {
		cs.addError(pos, fmt.Sprintf("negative shift count: %s", c.String()))
		return 0, false
	}
	shift, ok := gconstant.Int64Val(c)
	if !ok || shift > maxConstShift {
		cs.addError(pos, fmt.Sprintf("shift count too large: %s", c.String()))
		return 0, false
	}
	return uint(shift), true
}

// intBitSize is the number of bits in an int, which is the same in Go and the shading languages.
const intBitSize = 32

// intVectorConstructor returns the built-in function that constructs a vector of the integer vector type t.
func intVectorConstructor(t *shaderir.Type) shaderir.BuiltinFunc {
	switch t.Main {
	case shaderir.IVec2:
		return shaderir.IVec2F
	case shaderir.IVec3:
		return shaderir.IVec3F
	case shaderir.IVec4:
		return shaderir.IVec4F
	}
	panic("shader: the type must be an integer vector type")
}

// intConstExpr returns an expression for the int constant n.
func intConstExpr(n int64) shaderir.Expr {
	return shaderir.Expr{Type: shaderir.NumberExpr, Const: gconstant.MakeInt64(n)}
}

// runtimeIntZeroExpr returns a non-constant expression of the integer type t with all the bits cleared.
func runtimeIntZeroExpr(t *shaderir.Type) shaderir.Expr {
	f := shaderir.IntF
	if t.Main != shaderir.Int {
		f = intVectorConstructor(t)
	}
	return shaderir.Expr{
		Type: shaderir.Call,
		Exprs: []shaderir.Expr{
			{Type: shaderir.BuiltinFuncExpr, BuiltinFunc: f},
			intConstExpr(0),
		},
	}
}

// intZeroExpr returns an expression of the integer type t with all the bits cleared.
func intZeroExpr(t *shaderir.Type) shaderir.Expr {
	if t.Main == shaderir.Int {
		return intConstExpr(0)
	}
	return runtimeIntZeroExpr(t)
}

// intComponentExpr returns an expression for the i-th component of the integer vector expression x.
func intComponentExpr(x shaderir.Expr, i int) shaderir.Expr {
	return shaderir.Expr{
		Type: shaderir.FieldSelector,
		Exprs: []shaderir.Expr{
			x,
			{Type: shaderir.SwizzlingExpr, Swizzling: "xyzw"[i : i+1], SwizzlingSet: shaderir.SwizzlingSetXYZW},
		},
	}
}

// intBinaryExpr returns the binary operation x op y.
func intBinaryExpr(op shaderir.Op, x, y shaderir.Expr) shaderir.Expr {
	return shaderir.Expr{Type: shaderir.Binary, Op: op, Exprs: []shaderir.Expr{x, y}}
}

// intSelectionExpr returns a selection that gives y when the scalar bool expression c is true, or z otherwise.
func intSelectionExpr(c, y, z shaderir.Expr) shaderir.Expr {
	return shaderir.Expr{Type: shaderir.Selection, Exprs: []shaderir.Expr{c, y, z}}
}

// outOfRangeShiftCountExpr returns a scalar bool expression that is true when the int shift count n is negative
// or intBitSize or more, i.e., when the shading languages leave the shift undefined.
func outOfRangeShiftCountExpr(n shaderir.Expr) shaderir.Expr {
	return intBinaryExpr(shaderir.OrOr,
		intBinaryExpr(shaderir.LessThanOp, n, intConstExpr(0)),
		intBinaryExpr(shaderir.GreaterThanOp, n, intConstExpr(intBitSize-1)))
}

// definedIntBinaryExpr returns an expression for the integer operation x op y of the result type t, where x is
// a scalar or a vector, y is a scalar int and op is one of Div, ModOp, LeftShift and RightShift. The result is
// defined on every backend. See lowerIntBinaryOp for the semantics.
func definedIntBinaryExpr(op shaderir.Op, x shaderir.Expr, t *shaderir.Type, y shaderir.Expr) shaderir.Expr {
	switch op {
	case shaderir.LeftShift:
		// A left shift by an out-of-range count is 0.
		return intSelectionExpr(outOfRangeShiftCountExpr(y), intZeroExpr(t), intBinaryExpr(op, x, y))
	case shaderir.RightShift:
		// A right shift by an out-of-range count fills every bit with the sign bit, like a right shift by
		// intBitSize-1.
		return intBinaryExpr(op, x, intSelectionExpr(outOfRangeShiftCountExpr(y), intConstExpr(intBitSize-1), y))
	case shaderir.Div, shaderir.ModOp:
		// A division or a remainder by zero is 0.
		return intSelectionExpr(intBinaryExpr(shaderir.EqualOp, y, intConstExpr(0)), intZeroExpr(t), intBinaryExpr(op, x, y))
	}
	panic("shader: unexpected operator")
}

// exprMustEvaluate reports whether e or any of its subexpressions calls a user-defined function or a
// derivative built-in function. Such calls must remain in the original control flow and must not be skipped
// by a lowered guard.
func exprMustEvaluate(e shaderir.Expr) bool {
	if e.Type == shaderir.Call && len(e.Exprs) > 0 {
		callee := e.Exprs[0]
		if callee.Type == shaderir.FunctionExpr {
			return true
		}
		if callee.Type == shaderir.BuiltinFuncExpr {
			switch callee.BuiltinFunc {
			case shaderir.Dfdx, shaderir.Dfdy, shaderir.Fwidth:
				return true
			}
		}
	}
	for _, sub := range e.Exprs {
		if exprMustEvaluate(sub) {
			return true
		}
	}
	return false
}

// checkIntConstRangeInExpr reports an error at pos for every integer constant in e that does not fit in a 32-bit
// integer, as checkIntConstRangeInStmts does for the constants that reach the generated statements. An operand
// that lowering discards never reaches those statements, so it must be checked here before it is dropped.
func (cs *compileState) checkIntConstRangeInExpr(pos token.Pos, e shaderir.Expr) bool {
	ok := true
	if e.Type == shaderir.NumberExpr {
		ok = cs.checkIntConstRange(pos, e.Const)
	}
	for _, sub := range e.Exprs {
		if !cs.checkIntConstRangeInExpr(pos, sub) {
			ok = false
		}
	}
	return ok
}

// lowerIntBinaryOp returns an expression for the integer operation x op y, where x and y have the integer types
// xt and yt, and the statements that must precede the expression. op must be one of Div, ModOp, LeftShift and
// RightShift. yt is a scalar int, or the same vector type as xt, or xt is a scalar int and yt is a vector (int /
// ivecN). A constant shift count is validated at pos with the error's operator tok, and ok is false when it is
// invalid.
//
// The shading languages leave the result undefined when a shift count is negative or intBitSize or more, and
// when a divisor is zero, and the backends disagree on the results (#3791). Give the operations Go's results
// where Go defines them: a left shift by such a count is 0, and a right shift fills every bit with the sign
// bit. As a shader cannot panic like Go does for a negative count or a zero divisor, a negative count gives
// the same results as a count of intBitSize or more, and a division or a remainder by zero gives 0.
func (cs *compileState) lowerIntBinaryOp(block *block, pos token.Pos, tok token.Token, op shaderir.Op, x shaderir.Expr, xt shaderir.Type, y shaderir.Expr, yt shaderir.Type) (expr shaderir.Expr, stmts []shaderir.Stmt, ok bool) {
	if y.Const != nil {
		if op == shaderir.LeftShift || op == shaderir.RightShift {
			count, valid := cs.shiftCount(pos, tok, y.Const)
			if !valid {
				return shaderir.Expr{}, nil, false
			}
			if count >= intBitSize {
				if op == shaderir.LeftShift {
					if exprMustEvaluate(x) {
						var ss []shaderir.Stmt
						_, ss = cs.temporary(block, x, xt)
						stmts = append(stmts, ss...)
					} else if !cs.checkIntConstRangeInExpr(pos, x) {
						// x is discarded below, so the range check on the statements would never see its constants.
						return shaderir.Expr{}, nil, false
					}
					// Keep the lowered zero a runtime value so an enclosing division follows the
					// runtime zero-divisor rule rather than rejecting the shader with a constant
					// division by zero.
					return runtimeIntZeroExpr(&xt), stmts, true
				}
				y = intConstExpr(intBitSize - 1)
			}
		}
		return intBinaryExpr(op, x, y), stmts, true
	}

	// Evaluate x before the generated condition (and before y) so derivatives and calls execute in the
	// original control flow and x is evaluated only once even when y is a vector.
	x, ss := cs.temporary(block, x, xt)
	stmts = append(stmts, ss...)

	// The lowered expression refers to y more than once, so evaluate it only once.
	y, ss = cs.temporary(block, y, yt)
	stmts = append(stmts, ss...)

	if !yt.IsIntVector() {
		return definedIntBinaryExpr(op, x, &xt, y), stmts, true
	}

	// Each component of y needs its own condition, and only Metal allows a vector condition in a selection.
	// Apply the operation component-wise. x is a vector of the same type as y, or a scalar int that every
	// component shares (int / ivecN).
	es := []shaderir.Expr{{Type: shaderir.BuiltinFuncExpr, BuiltinFunc: intVectorConstructor(&yt)}}
	intT := shaderir.Type{Main: shaderir.Int}
	for i := range yt.VectorElementCount() {
		xi := x
		if xt.IsIntVector() {
			xi = intComponentExpr(x, i)
		}
		es = append(es, definedIntBinaryExpr(op, xi, &intT, intComponentExpr(y, i)))
	}
	return shaderir.Expr{Type: shaderir.Call, Exprs: es}, stmts, true
}

func newSubBlock(outer *block) *block {
	return &block{
		outer: outer,
		ir: &shaderir.Block{
			LocalVarIndexOffset: outer.totalLocalVariableCount(),
		},
	}
}

// temporary returns an expression for the value of the expression e of type t, along with the assignment
// statement that stores the value. A local variable or a constant needs no evaluation, so it is returned as is
// with no statement.
func (cs *compileState) temporary(block *block, e shaderir.Expr, t shaderir.Type) (shaderir.Expr, []shaderir.Stmt) {
	if e.Type == shaderir.LocalVariable || e.Const != nil {
		return e, nil
	}
	idx := block.totalLocalVariableCount()
	block.vars = append(block.vars, variable{
		typ: t,
	})
	return shaderir.Expr{Type: shaderir.LocalVariable, Index: idx}, []shaderir.Stmt{
		{
			Type: shaderir.Assign,
			Exprs: []shaderir.Expr{
				{Type: shaderir.LocalVariable, Index: idx},
				e,
			},
		},
	}
}

func (cs *compileState) parseBinaryExpr(b *block, fname string, e *ast.BinaryExpr, markLocalVariableUsed bool) ([]shaderir.Expr, []shaderir.Type, []shaderir.Stmt, bool) {
	var stmts []shaderir.Stmt

	// Parse LHS first for the order of the statements.
	lhs, ts, ss, ok := cs.parseExpr(b, fname, e.X, markLocalVariableUsed)
	if !ok {
		return nil, nil, nil, false
	}
	if len(lhs) != 1 {
		cs.addError(e.Pos(), fmt.Sprintf("multiple-value context is not available at a binary operator: %s", e.X))
		return nil, nil, nil, false
	}
	stmts = append(stmts, ss...)
	if len(ts) == 0 {
		cs.addError(e.Pos(), fmt.Sprintf("unexpected binary operator: %s", e.X))
		return nil, nil, nil, false
	}
	lhst := ts[0]

	shortCircuit := e.Op == token.LAND || e.Op == token.LOR
	var rhsBlock *block
	var tmpIdx int
	rhsTargetBlock := b
	if shortCircuit {
		// Reserve the result variable before creating rhsBlock so its LocalVarIndexOffset
		// accounts for it, and evaluate e.Y in a child block so both the right-hand side
		// expression and any statements it emits stay guarded by the short-circuit condition.
		tmpIdx = b.totalLocalVariableCount()
		b.vars = append(b.vars, variable{
			typ: shaderir.Type{Main: shaderir.Bool},
		})
		rhsBlock = newSubBlock(b)
		rhsTargetBlock = rhsBlock
	}
	popShortCircuitTmp := func() {
		if shortCircuit {
			b.vars = b.vars[:len(b.vars)-1]
		}
	}

	rhs, ts, rss, ok := cs.parseExpr(rhsTargetBlock, fname, e.Y, markLocalVariableUsed)
	if !ok {
		popShortCircuitTmp()
		return nil, nil, nil, false
	}
	if len(rhs) != 1 {
		popShortCircuitTmp()
		cs.addError(e.Pos(), fmt.Sprintf("multiple-value context is not available at a binary operator: %s", e.Y))
		return nil, nil, nil, false
	}
	if len(ts) == 0 {
		popShortCircuitTmp()
		cs.addError(e.Pos(), fmt.Sprintf("unexpected binary operator: %s", e.Y))
		return nil, nil, nil, false
	}
	rhst := ts[0]

	if lhs[0].Type == shaderir.Blank || rhs[0].Type == shaderir.Blank {
		popShortCircuitTmp()
		cs.addError(e.Pos(), "cannot use _ as value")
		return nil, nil, nil, false
	}

	op := e.Op
	// https://pkg.go.dev/go/constant/#BinaryOp
	// "To force integer division of Int operands, use op == token.QUO_ASSIGN instead of
	// token.QUO; the result is guaranteed to be Int in this case."
	if op == token.QUO && lhs[0].Const != nil && lhs[0].Const.Kind() == gconstant.Int && rhs[0].Const != nil && rhs[0].Const.Kind() == gconstant.Int {
		op = token.QUO_ASSIGN
	}

	op2, ok := shaderir.OpFromToken(e.Op, lhst, rhst)
	if !ok {
		popShortCircuitTmp()
		cs.addError(e.Pos(), fmt.Sprintf("unexpected operator: %s", e.Op))
		return nil, nil, nil, false
	}

	// Resolve untyped constants.
	l, r, ok := shaderir.ResolveUntypedConstsForBinaryOp(op2, lhs[0].Const, rhs[0].Const, lhst, rhst)
	if !ok {
		popShortCircuitTmp()
		cs.addError(e.Pos(), fmt.Sprintf("types don't match: %s %s %s", typeString(lhst, lhs[0].Const), op, typeString(rhst, rhs[0].Const)))
		return nil, nil, nil, false
	}
	lhs[0].Const, rhs[0].Const = l, r

	// If either is typed, resolve the other type.
	// If both are untyped, keep them untyped.
	if lhst.Main != shaderir.None || rhst.Main != shaderir.None {
		if lhs[0].Const != nil {
			switch lhs[0].Const.Kind() {
			case gconstant.Float:
				lhst = shaderir.Type{Main: shaderir.Float}
			case gconstant.Int:
				lhst = shaderir.Type{Main: shaderir.Int}
			case gconstant.Bool:
				lhst = shaderir.Type{Main: shaderir.Bool}
			}
		}
		if rhs[0].Const != nil {
			switch rhs[0].Const.Kind() {
			case gconstant.Float:
				rhst = shaderir.Type{Main: shaderir.Float}
			case gconstant.Int:
				rhst = shaderir.Type{Main: shaderir.Int}
			case gconstant.Bool:
				rhst = shaderir.Type{Main: shaderir.Bool}
			}
		}
	}

	t, ok := shaderir.TypeFromBinaryOp(op2, lhst, rhst, lhs[0].Const, rhs[0].Const)
	if !ok {
		popShortCircuitTmp()
		cs.addError(e.Pos(), fmt.Sprintf("types don't match: %s %s %s", typeString(lhst, lhs[0].Const), op, typeString(rhst, rhs[0].Const)))
		return nil, nil, nil, false
	}

	if shortCircuit {
		// Rewrite every non-constant && / || (and any whose RHS emitted statements or locals)
		// to an if-statement so short-circuiting holds on every backend, including DirectX
		// where D3DCompile can evaluate both sides of && / ||.
		if lhs[0].Const == nil || rhs[0].Const == nil || len(rss) > 0 || len(rhsBlock.vars) > 0 {
			for _, v := range rhsBlock.vars {
				rhsBlock.ir.LocalVars = append(rhsBlock.ir.LocalVars, v.typ)
			}
			tmp := shaderir.Expr{Type: shaderir.LocalVariable, Index: tmpIdx}
			stmts = append(stmts, shaderir.Stmt{
				Type:  shaderir.Assign,
				Exprs: []shaderir.Expr{tmp, lhs[0]},
			})
			rss = append(rss, shaderir.Stmt{
				Type:  shaderir.Assign,
				Exprs: []shaderir.Expr{tmp, rhs[0]},
			})
			rhsBlock.ir.Stmts = rss
			if !cs.checkIntConstRangeInStmts(e.Y.Pos(), rhsBlock.ir.Stmts) {
				return nil, nil, nil, false
			}
			cond := tmp
			if e.Op == token.LOR {
				cond = shaderir.Expr{
					Type:  shaderir.Unary,
					Op:    shaderir.NotOp,
					Exprs: []shaderir.Expr{tmp},
				}
			}
			stmts = append(stmts, shaderir.Stmt{
				Type:   shaderir.If,
				Exprs:  []shaderir.Expr{cond},
				Blocks: []*shaderir.Block{rhsBlock.ir},
			})
			return []shaderir.Expr{tmp}, []shaderir.Type{t}, stmts, true
		}
		popShortCircuitTmp()
	} else {
		stmts = append(stmts, rss...)
	}

	// A constant zero divisor is an error even when the dividend is not a constant.
	if (op == token.QUO || op == token.QUO_ASSIGN || op == token.REM) && isConstZero(rhs[0].Const) {
		cs.addError(e.Y.Pos(), "division by zero")
		return nil, nil, nil, false
	}

	if lhs[0].Const != nil && rhs[0].Const != nil {
		var v gconstant.Value
		switch op {
		case token.LAND, token.LOR:
			b := gconstant.BoolVal(gconstant.BinaryOp(lhs[0].Const, op, rhs[0].Const))
			v = gconstant.MakeBool(b)
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
			v = gconstant.MakeBool(gconstant.Compare(lhs[0].Const, op, rhs[0].Const))
		case token.SHL, token.SHR:
			shift, ok := cs.shiftCount(e.Pos(), e.Op, rhs[0].Const)
			if !ok {
				return nil, nil, nil, false
			}
			v = gconstant.Shift(lhs[0].Const, op, shift)
		default:
			v = gconstant.BinaryOp(lhs[0].Const, op, rhs[0].Const)
		}

		return []shaderir.Expr{
			{
				Type:  shaderir.NumberExpr,
				Const: v,
			},
		}, []shaderir.Type{t}, stmts, true
	}

	expr := shaderir.Expr{
		Type:  shaderir.Binary,
		Op:    op2,
		Exprs: []shaderir.Expr{lhs[0], rhs[0]},
	}
	// Shifts and remainders are integer-only. A division is lowered only when it is an integer division.
	if op2 == shaderir.ModOp || op2 == shaderir.LeftShift || op2 == shaderir.RightShift ||
		(op2 == shaderir.Div && (t.Main == shaderir.Int || t.IsIntVector())) {
		var ss []shaderir.Stmt
		var ok bool
		expr, ss, ok = cs.lowerIntBinaryOp(b, e.Pos(), e.Op, op2, lhs[0], lhst, rhs[0], rhst)
		if !ok {
			return nil, nil, nil, false
		}
		stmts = append(stmts, ss...)
	}

	return []shaderir.Expr{expr}, []shaderir.Type{t}, stmts, true
}

func (cs *compileState) parseExpr(block *block, fname string, expr ast.Expr, markLocalVariableUsed bool) ([]shaderir.Expr, []shaderir.Type, []shaderir.Stmt, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		switch e.Kind {
		case token.INT:
			// The type is not determined yet.
			return []shaderir.Expr{
				{
					Type:  shaderir.NumberExpr,
					Const: gconstant.MakeFromLiteral(e.Value, e.Kind, 0),
				},
			}, []shaderir.Type{{}}, nil, true
		case token.FLOAT:
			// The type is not determined yet.
			return []shaderir.Expr{
				{
					Type:  shaderir.NumberExpr,
					Const: gconstant.MakeFromLiteral(e.Value, e.Kind, 0),
				},
			}, []shaderir.Type{{}}, nil, true
		default:
			cs.addError(e.Pos(), fmt.Sprintf("literal not implemented: %#v", e))
		}

	case *ast.BinaryExpr:
		return cs.parseBinaryExpr(block, fname, e, markLocalVariableUsed)

	case *ast.CallExpr:
		var (
			args         []shaderir.Expr
			argts        []shaderir.Type
			argPositions []token.Pos
			stmts        []shaderir.Stmt
		)

		// Parse the argument first for the order of the statements.
		for _, a := range e.Args {
			es, ts, ss, ok := cs.parseExpr(block, fname, a, markLocalVariableUsed)
			if !ok {
				return nil, nil, nil, false
			}
			if len(es) == 0 {
				cs.addError(a.Pos(), "cannot use an expression with no value as an argument")
				return nil, nil, nil, false
			}
			if len(es) > 1 && len(e.Args) > 1 {
				cs.addError(a.Pos(), fmt.Sprintf("single-value context and multiple-value context cannot be mixed: %s", e.Fun))
				return nil, nil, nil, false
			}
			for _, expr := range es {
				if expr.Type == shaderir.Blank {
					cs.addError(a.Pos(), "cannot use _ as value")
					return nil, nil, nil, false
				}
			}
			args = append(args, es...)
			argts = append(argts, ts...)
			for range es {
				argPositions = append(argPositions, a.Pos())
			}
			stmts = append(stmts, ss...)
		}

		callee, ok := cs.parseCallee(block, e.Fun)
		if !ok {
			return nil, nil, nil, false
		}

		// For built-in functions, we can call this in this position. Return an expression for the function
		// call.
		if callee.Type == shaderir.BuiltinFuncExpr {
			// Process compile-time evaluations.
			switch callee.BuiltinFunc {
			case shaderir.Len, shaderir.Cap:
				if len(args) != 1 {
					cs.addError(argCountErrorPos(e, argPositions, 1), fmt.Sprintf("number of %s's arguments must be 1 but %d", callee.BuiltinFunc, len(args)))
					return nil, nil, nil, false
				}
				if argts[0].Main != shaderir.Array {
					cs.addError(argPositions[0], fmt.Sprintf("%s takes an array but %s", callee.BuiltinFunc, typeString(argts[0], args[0].Const)))
					return nil, nil, nil, false
				}
				return []shaderir.Expr{
					{
						Type:  shaderir.NumberExpr,
						Const: gconstant.MakeInt64(int64(argts[0].Length)),
					},
				}, []shaderir.Type{{Main: shaderir.Int}}, stmts, true
			case shaderir.BoolF:
				if len(args) == 1 && args[0].Const != nil {
					if args[0].Const.Kind() != gconstant.Bool {
						cs.addError(argPositions[0], fmt.Sprintf("cannot convert %s to type bool", args[0].Const.String()))
						return nil, nil, nil, false
					}
					return []shaderir.Expr{
						{
							Type:  shaderir.NumberExpr,
							Const: args[0].Const,
						},
					}, []shaderir.Type{{Main: shaderir.Bool}}, stmts, true
				}
			case shaderir.IntF:
				if len(args) == 1 && args[0].Const != nil {
					// For constants, a cast-like function doesn't work as a cast.
					// For example, `int(1.1)` is invalid.
					v := gconstant.ToInt(args[0].Const)
					if v.Kind() == gconstant.Unknown {
						cs.addError(argPositions[0], fmt.Sprintf("cannot convert %s to type int", args[0].Const.String()))
						return nil, nil, nil, false
					}
					return []shaderir.Expr{
						{
							Type:  shaderir.NumberExpr,
							Const: v,
						},
					}, []shaderir.Type{{Main: shaderir.Int}}, stmts, true
				}
			case shaderir.FloatF:
				if len(args) == 1 && args[0].Const != nil {
					v := gconstant.ToFloat(args[0].Const)
					if v.Kind() == gconstant.Unknown {
						cs.addError(argPositions[0], fmt.Sprintf("cannot convert %s to type float", args[0].Const.String()))
						return nil, nil, nil, false
					}
					return []shaderir.Expr{
						{
							Type:  shaderir.NumberExpr,
							Const: v,
						},
					}, []shaderir.Type{{Main: shaderir.Float}}, stmts, true
				}
			}

			// Process the expression as a regular function call.
			var finalType shaderir.Type
			switch callee.BuiltinFunc {
			case shaderir.BoolF:
				if err := checkArgsForBoolBuiltinFunc(args, argts); err != nil {
					cs.addError(e.Pos(), err.Error())
					return nil, nil, nil, false
				}
				finalType = shaderir.Type{Main: shaderir.Bool}
			case shaderir.IntF:
				if err := checkArgsForIntBuiltinFunc(args, argts); err != nil {
					cs.addError(e.Pos(), err.Error())
					return nil, nil, nil, false
				}
				finalType = shaderir.Type{Main: shaderir.Int}
			case shaderir.FloatF:
				if err := checkArgsForFloatBuiltinFunc(args, argts); err != nil {
					cs.addError(e.Pos(), err.Error())
					return nil, nil, nil, false
				}
				finalType = shaderir.Type{Main: shaderir.Float}
			case shaderir.Vec2F:
				if err := checkArgsForVec2BuiltinFunc(args, argts); err != nil {
					cs.addError(e.Pos(), err.Error())
					return nil, nil, nil, false
				}
				for i := range args {
					if args[i].Const == nil {
						continue
					}
					args[i].Const = gconstant.ToFloat(args[i].Const)
					argts[i] = shaderir.Type{Main: shaderir.Float}
				}
				finalType = shaderir.Type{Main: shaderir.Vec2}
			case shaderir.Vec3F:
				if err := checkArgsForVec3BuiltinFunc(args, argts); err != nil {
					cs.addError(e.Pos(), err.Error())
					return nil, nil, nil, false
				}
				for i := range args {
					if args[i].Const == nil {
						continue
					}
					args[i].Const = gconstant.ToFloat(args[i].Const)
					argts[i] = shaderir.Type{Main: shaderir.Float}
				}
				finalType = shaderir.Type{Main: shaderir.Vec3}
			case shaderir.Vec4F:
				if err := checkArgsForVec4BuiltinFunc(args, argts); err != nil {
					cs.addError(e.Pos(), err.Error())
					return nil, nil, nil, false
				}
				for i := range args {
					if args[i].Const == nil {
						continue
					}
					args[i].Const = gconstant.ToFloat(args[i].Const)
					argts[i] = shaderir.Type{Main: shaderir.Float}
				}
				finalType = shaderir.Type{Main: shaderir.Vec4}
			case shaderir.IVec2F:
				if err := checkArgsForIVec2BuiltinFunc(args, argts); err != nil {
					cs.addError(e.Pos(), err.Error())
					return nil, nil, nil, false
				}
				finalType = shaderir.Type{Main: shaderir.IVec2}
			case shaderir.IVec3F:
				if err := checkArgsForIVec3BuiltinFunc(args, argts); err != nil {
					cs.addError(e.Pos(), err.Error())
					return nil, nil, nil, false
				}
				finalType = shaderir.Type{Main: shaderir.IVec3}
			case shaderir.IVec4F:
				if err := checkArgsForIVec4BuiltinFunc(args, argts); err != nil {
					cs.addError(e.Pos(), err.Error())
					return nil, nil, nil, false
				}
				finalType = shaderir.Type{Main: shaderir.IVec4}
			case shaderir.Mat2F:
				if err := checkArgsForMat2BuiltinFunc(args, argts); err != nil {
					cs.addError(e.Pos(), err.Error())
					return nil, nil, nil, false
				}
				if len(args) == 1 && argts[0].Main == shaderir.Mat2 {
					// A matrix constructor with a matrix argument is a copy. Return the argument itself
					// so that the backends see a single argument only for a scalar.
					return args, argts, stmts, true
				}
				for i := range args {
					if args[i].Const == nil {
						continue
					}
					args[i].Const = gconstant.ToFloat(args[i].Const)
					argts[i] = shaderir.Type{Main: shaderir.Float}
				}
				finalType = shaderir.Type{Main: shaderir.Mat2}
			case shaderir.Mat3F:
				if err := checkArgsForMat3BuiltinFunc(args, argts); err != nil {
					cs.addError(e.Pos(), err.Error())
					return nil, nil, nil, false
				}
				if len(args) == 1 && argts[0].Main == shaderir.Mat3 {
					return args, argts, stmts, true
				}
				for i := range args {
					if args[i].Const == nil {
						continue
					}
					args[i].Const = gconstant.ToFloat(args[i].Const)
					argts[i] = shaderir.Type{Main: shaderir.Float}
				}
				finalType = shaderir.Type{Main: shaderir.Mat3}
			case shaderir.Mat4F:
				if err := checkArgsForMat4BuiltinFunc(args, argts); err != nil {
					cs.addError(e.Pos(), err.Error())
					return nil, nil, nil, false
				}
				if len(args) == 1 && argts[0].Main == shaderir.Mat4 {
					return args, argts, stmts, true
				}
				for i := range args {
					if args[i].Const == nil {
						continue
					}
					args[i].Const = gconstant.ToFloat(args[i].Const)
					argts[i] = shaderir.Type{Main: shaderir.Float}
				}
				finalType = shaderir.Type{Main: shaderir.Mat4}
			case shaderir.TexelAt:
				if len(args) != 2 {
					cs.addError(argCountErrorPos(e, argPositions, 2), fmt.Sprintf("number of %s's arguments must be 2 but %d", callee.BuiltinFunc, len(args)))
					return nil, nil, nil, false
				}
				if argts[0].Main != shaderir.Texture {
					cs.addError(argPositions[0], fmt.Sprintf("cannot use %s as texture value in %s", argts[0].String(), argumentName(string(callee.BuiltinFunc), 0, len(args))))
					return nil, nil, nil, false
				}
				if argts[1].Main != shaderir.Vec2 {
					cs.addError(argPositions[1], fmt.Sprintf("cannot use %s as vec2 value in %s", argts[1].String(), argumentName(string(callee.BuiltinFunc), 1, len(args))))
					return nil, nil, nil, false
				}
				finalType = shaderir.Type{Main: shaderir.Vec4}
			case shaderir.FrontFacing:
				if len(args) != 0 {
					cs.addError(argCountErrorPos(e, argPositions, 0), fmt.Sprintf("number of %s's arguments must be 0 but %d", callee.BuiltinFunc, len(args)))
					return nil, nil, nil, false
				}
				if fname != cs.fragmentEntry {
					cs.addError(e.Pos(), fmt.Sprintf("frontfacing is available only in %s", cs.fragmentEntry))
					return nil, nil, nil, false
				}
				finalType = shaderir.Type{Main: shaderir.Bool}
			case shaderir.DiscardF:
				if len(args) != 0 {
					cs.addError(argCountErrorPos(e, argPositions, 0), fmt.Sprintf("number of %s's arguments must be 0 but %d", callee.BuiltinFunc, len(args)))
					return nil, nil, nil, false
				}
				if fname != cs.fragmentEntry {
					cs.addError(e.Pos(), fmt.Sprintf("discard is available only in %s", cs.fragmentEntry))
					return nil, nil, nil, false
				}
				stmts = append(stmts, shaderir.Stmt{
					Type: shaderir.Discard,
				})
				return nil, nil, stmts, true
			case shaderir.Clamp, shaderir.Mix, shaderir.Smoothstep, shaderir.Faceforward, shaderir.Refract:
				// 3 arguments
				if len(args) != 3 {
					cs.addError(argCountErrorPos(e, argPositions, 3), fmt.Sprintf("number of %s's arguments must be 3 but %d", callee.BuiltinFunc, len(args)))
					return nil, nil, nil, false
				}
				switch callee.BuiltinFunc {
				case shaderir.Clamp:
					if kind, _ := resolveConstKind(args, argts); kind != gconstant.Unknown {
						switch kind {
						case gconstant.Int:
							for i, arg := range args {
								if arg.Const == nil {
									if argts[i].Main != shaderir.Int {
										cs.addError(argPositions[i], fmt.Sprintf("%s's arguments don't match: %s, %s, and %s", callee.BuiltinFunc, argts[0].String(), argts[1].String(), argts[2].String()))
										return nil, nil, nil, false
									}
									continue
								}
								v := gconstant.ToInt(arg.Const)
								if v.Kind() == gconstant.Unknown {
									cs.addError(argPositions[i], fmt.Sprintf("cannot convert %s to type int", arg.Const.String()))
									return nil, nil, nil, false
								}
								args[i].Const = gconstant.ToInt(args[i].Const)
								argts[i] = shaderir.Type{Main: shaderir.Int}
							}
						case gconstant.Float:
							for i, arg := range args {
								if arg.Const == nil {
									if argts[i].Main != shaderir.Float {
										cs.addError(argPositions[i], fmt.Sprintf("%s's arguments don't match: %s, %s, and %s", callee.BuiltinFunc, argts[0].String(), argts[1].String(), argts[2].String()))
										return nil, nil, nil, false
									}
									continue
								}
								v := gconstant.ToFloat(arg.Const)
								if v.Kind() == gconstant.Unknown {
									cs.addError(argPositions[i], fmt.Sprintf("cannot convert %s to type float", arg.Const.String()))
									return nil, nil, nil, false
								}
								args[i].Const = gconstant.ToFloat(args[i].Const)
								argts[i] = shaderir.Type{Main: shaderir.Float}
							}
						}
					}
					if argts[0].IsIntVector() {
						for i := 1; i < 3; i++ {
							if args[i].Const != nil {
								v := gconstant.ToInt(args[i].Const)
								if v.Kind() == gconstant.Unknown {
									cs.addError(argPositions[i], fmt.Sprintf("cannot convert %s to type int", args[i].Const.String()))
									return nil, nil, nil, false
								}
								args[i].Const = v
								argts[i] = shaderir.Type{Main: shaderir.Int}
							}
						}
					}
					if argts[0].IsFloatVector() {
						for i := 1; i < 3; i++ {
							if args[i].Const != nil {
								v := gconstant.ToFloat(args[i].Const)
								if v.Kind() == gconstant.Unknown {
									cs.addError(argPositions[i], fmt.Sprintf("cannot convert %s to type float", args[i].Const.String()))
									return nil, nil, nil, false
								}
								args[i].Const = v
								argts[i] = shaderir.Type{Main: shaderir.Float}
							}
						}
					}
				default:
					for i := range args {
						// If the argument is a non-typed constant value, treat this as a float value (#1874).
						if args[i].Const != nil && argts[i].Main == shaderir.None && gconstant.ToFloat(args[i].Const).Kind() != gconstant.Unknown {
							args[i].Const = gconstant.ToFloat(args[i].Const)
							argts[i] = shaderir.Type{Main: shaderir.Float}
						}
					}
				}
				for i := range args {
					switch callee.BuiltinFunc {
					case shaderir.Clamp:
						if argts[i].Main != shaderir.Float && !argts[i].IsFloatVector() && argts[i].Main != shaderir.Int && !argts[i].IsIntVector() {
							cs.addError(argPositions[i], fmt.Sprintf("cannot use %s as float, vecN, int, or ivecN value in %s", argts[i].String(), argumentName(string(callee.BuiltinFunc), i, len(args))))
							return nil, nil, nil, false
						}
					default:
						if argts[i].Main != shaderir.Float && !argts[i].IsFloatVector() {
							cs.addError(argPositions[i], fmt.Sprintf("cannot use %s as float, vec2, vec3, or vec4 value in %s", argts[i].String(), argumentName(string(callee.BuiltinFunc), i, len(args))))
							return nil, nil, nil, false
						}
					}
				}
				switch callee.BuiltinFunc {
				case shaderir.Clamp:
					if !((argts[0].Equal(&argts[1]) && argts[0].Equal(&argts[2])) ||
						(argts[0].IsFloatVector() && argts[1].Main == shaderir.Float && argts[2].Main == shaderir.Float) ||
						(argts[0].IsIntVector() && argts[1].Main == shaderir.Int && argts[2].Main == shaderir.Int)) {
						cs.addError(e.Pos(), fmt.Sprintf("the second and the third arguments for %s must equal the first argument %s or float or int but %s and %s", callee.BuiltinFunc, argts[0].String(), argts[1].String(), argts[2].String()))
						return nil, nil, nil, false
					}
				case shaderir.Mix:
					if !argts[0].Equal(&argts[1]) {
						cs.addError(argPositions[1], fmt.Sprintf("%s and %s don't match in argument to %s", argts[0].String(), argts[1].String(), callee.BuiltinFunc))
						return nil, nil, nil, false
					}
					if !argts[0].Equal(&argts[2]) && argts[2].Main != shaderir.Float {
						cs.addError(argPositions[2], fmt.Sprintf("the third argument for %s must equal the first/second argument %s or float but %s", callee.BuiltinFunc, argts[0].String(), argts[2].String()))
						return nil, nil, nil, false
					}
				case shaderir.Smoothstep:
					if (!argts[0].Equal(&argts[1]) || !argts[0].Equal(&argts[2])) && (argts[0].Main != shaderir.Float || argts[1].Main != shaderir.Float) {
						cs.addError(e.Pos(), fmt.Sprintf("the first and the second arguments for %s must equal the third argument %s or float but %s and %s", callee.BuiltinFunc, argts[2].String(), argts[0].String(), argts[1].String()))
						return nil, nil, nil, false
					}
				case shaderir.Refract:
					if !argts[0].Equal(&argts[1]) {
						cs.addError(argPositions[1], fmt.Sprintf("%s and %s don't match in argument to %s", argts[0].String(), argts[1].String(), callee.BuiltinFunc))
						return nil, nil, nil, false
					}
					if argts[2].Main != shaderir.Float {
						cs.addError(argPositions[2], fmt.Sprintf("cannot use %s as float value in %s", argts[2].String(), argumentName(string(callee.BuiltinFunc), 2, len(args))))
						return nil, nil, nil, false
					}
				default:
					if !argts[0].Equal(&argts[1]) || !argts[0].Equal(&argts[2]) {
						pos := argPositions[1]
						if argts[0].Equal(&argts[1]) {
							pos = argPositions[2]
						}
						cs.addError(pos, fmt.Sprintf("all the argument types for %s must be the same but %s, %s, and %s", callee.BuiltinFunc, argts[0].String(), argts[1].String(), argts[2].String()))
						return nil, nil, nil, false
					}
				}

				switch callee.BuiltinFunc {
				case shaderir.Smoothstep:
					finalType = argts[2]
				default:
					finalType = argts[0]
				}

			case shaderir.Min, shaderir.Max:
				if len(args) < 1 {
					cs.addError(argCountErrorPos(e, argPositions, 1), fmt.Sprintf("number of %s's arguments must be 1 or more but %d", callee.BuiltinFunc, len(args)))
					return nil, nil, nil, false
				}

				var hasVectors bool
				var hasScalars bool
				for i := range argts {
					if argts[i].IsFloatVector() || argts[i].IsIntVector() {
						hasVectors = true
						continue
					}
					if argts[i].Main == shaderir.Float || argts[i].Main == shaderir.Int || argts[i].Main == shaderir.None {
						hasScalars = true
						continue
					}
				}

				// Resolve the constant values.
				if hasVectors && hasScalars {
					// Vector values and scalar values are mixed. Resolve the constant kind based on the first vector argument.
					if argts[0].IsIntVector() {
						for i := 1; i < len(args); i++ {
							if args[i].Const != nil {
								v := gconstant.ToInt(args[i].Const)
								if v.Kind() == gconstant.Unknown {
									cs.addError(argPositions[i], fmt.Sprintf("cannot convert %s to type int", args[i].Const.String()))
									return nil, nil, nil, false
								}
								args[i].Const = v
								argts[i] = shaderir.Type{Main: shaderir.Int}
							}
						}
					} else if argts[0].IsFloatVector() {
						for i := 1; i < len(args); i++ {
							if args[i].Const != nil {
								v := gconstant.ToFloat(args[i].Const)
								if v.Kind() == gconstant.Unknown {
									cs.addError(argPositions[i], fmt.Sprintf("cannot convert %s to type float", args[i].Const.String()))
									return nil, nil, nil, false
								}
								args[i].Const = v
								argts[i] = shaderir.Type{Main: shaderir.Float}
							}
						}
					} else {
						cs.addError(argPositions[0], fmt.Sprintf("cannot use %s as vecN or ivecN value in %s", argts[0].String(), argumentName(string(callee.BuiltinFunc), 0, len(args))))
						return nil, nil, nil, false
					}
				} else {
					// Vector values and scalar values are not mixed. Resolve the constant kind based on all the arguments.
					if kind, _ := resolveConstKind(args, argts); kind != gconstant.Unknown {
						switch kind {
						case gconstant.Int:
							for i, arg := range args {
								if arg.Const == nil {
									if argts[i].Main != shaderir.Int {
										cs.addError(argPositions[i], fmt.Sprintf("%s's arguments must all be compatible types but got %s", callee.BuiltinFunc, argts[i].String()))
										return nil, nil, nil, false
									}
									continue
								}
								v := gconstant.ToInt(arg.Const)
								if v.Kind() == gconstant.Unknown {
									cs.addError(argPositions[i], fmt.Sprintf("cannot convert %s to type int", arg.Const.String()))
									return nil, nil, nil, false
								}
								args[i].Const = gconstant.ToInt(args[i].Const)
								argts[i] = shaderir.Type{Main: shaderir.Int}
							}
						case gconstant.Float:
							for i, arg := range args {
								if arg.Const == nil {
									if argts[i].Main != shaderir.Float {
										cs.addError(argPositions[i], fmt.Sprintf("%s's arguments must all be compatible types but got %s", callee.BuiltinFunc, argts[i].String()))
										return nil, nil, nil, false
									}
									continue
								}
								v := gconstant.ToFloat(arg.Const)
								if v.Kind() == gconstant.Unknown {
									cs.addError(argPositions[i], fmt.Sprintf("cannot convert %s to type float", arg.Const.String()))
									return nil, nil, nil, false
								}
								args[i].Const = gconstant.ToFloat(args[i].Const)
								argts[i] = shaderir.Type{Main: shaderir.Float}
							}
						}
					}
				}

				for i := range args {
					if argts[i].Main != shaderir.Float && !argts[i].IsFloatVector() && argts[i].Main != shaderir.Int && !argts[i].IsIntVector() {
						cs.addError(argPositions[i], fmt.Sprintf("cannot use %s as float, vecN, int, or ivecN value in %s", argts[i].String(), argumentName(string(callee.BuiltinFunc), i, len(args))))
						return nil, nil, nil, false
					}
				}

				if len(args) > 1 {
					baseType := argts[0]
					for i := 1; i < len(args); i++ {
						if len(args) == 2 {
							if !baseType.Equal(&argts[i]) {
								// Only allow vector + scalar (not scalar + vector)
								if !((baseType.IsFloatVector() && argts[i].Main == shaderir.Float) || (baseType.IsIntVector() && argts[i].Main == shaderir.Int)) {
									cs.addError(argPositions[i], fmt.Sprintf("invalid arguments %s and %s for %s", baseType.String(), argts[i].String(), callee.BuiltinFunc))
									return nil, nil, nil, false
								}
							}
						} else {
							if !baseType.Equal(&argts[i]) {
								cs.addError(argPositions[i], fmt.Sprintf("all argument types must be the same but got %s and %s for variadic %s", baseType.String(), argts[i].String(), callee.BuiltinFunc))
								return nil, nil, nil, false
							}
						}
					}
				}

				finalType = argts[0]

			case shaderir.Atan2, shaderir.Pow, shaderir.Mod, shaderir.Step, shaderir.Distance, shaderir.Dot, shaderir.Cross, shaderir.Reflect:
				// 2 arguments
				if len(args) != 2 {
					cs.addError(argCountErrorPos(e, argPositions, 2), fmt.Sprintf("number of %s's arguments must be 2 but %d", callee.BuiltinFunc, len(args)))
					return nil, nil, nil, false
				}

				switch callee.BuiltinFunc {
				default:
					for i := range args {
						if args[i].Const != nil && argts[i].Main == shaderir.None {
							// If the argument is a non-typed constant value, treat this as a float value (#1874).
							if gconstant.ToFloat(args[i].Const).Kind() != gconstant.Unknown {
								args[i].Const = gconstant.ToFloat(args[i].Const)
								argts[i] = shaderir.Type{Main: shaderir.Float}
							}
						}
					}
				}

				for i := range args {
					if argts[i].Main != shaderir.Float && !argts[i].IsFloatVector() {
						cs.addError(argPositions[i], fmt.Sprintf("cannot use %s as float, vec2, vec3, or vec4 value in %s", argts[i].String(), argumentName(string(callee.BuiltinFunc), i, len(args))))
						return nil, nil, nil, false
					}
				}

				switch callee.BuiltinFunc {
				case shaderir.Mod:
					if !argts[0].Equal(&argts[1]) && argts[1].Main != shaderir.Float {
						cs.addError(argPositions[1], fmt.Sprintf("the second argument for %s must equal the first argument %s or float but %s", callee.BuiltinFunc, argts[0].String(), argts[1].String()))
						return nil, nil, nil, false
					}
				case shaderir.Step:
					if !argts[0].Equal(&argts[1]) && argts[0].Main != shaderir.Float {
						cs.addError(argPositions[0], fmt.Sprintf("the first argument for %s must equal the second argument %s or float but %s", callee.BuiltinFunc, argts[1].String(), argts[0].String()))
						return nil, nil, nil, false
					}
				case shaderir.Cross:
					for i := range argts {
						if argts[i].Main != shaderir.Vec3 {
							cs.addError(argPositions[i], fmt.Sprintf("cannot use %s as vec3 value in %s", argts[i].String(), argumentName(string(callee.BuiltinFunc), i, len(args))))
							return nil, nil, nil, false
						}
					}
				default:
					if !argts[0].Equal(&argts[1]) {
						cs.addError(argPositions[1], fmt.Sprintf("%s and %s don't match in argument to %s", argts[0].String(), argts[1].String(), callee.BuiltinFunc))
						return nil, nil, nil, false
					}
				}
				switch callee.BuiltinFunc {
				case shaderir.Distance, shaderir.Dot:
					finalType = shaderir.Type{Main: shaderir.Float}
				case shaderir.Step:
					finalType = argts[1]
				default:
					finalType = argts[0]
				}

			default:
				// 1 argument
				if len(args) != 1 {
					cs.addError(argCountErrorPos(e, argPositions, 1), fmt.Sprintf("number of %s's arguments must be 1 but %d", callee.BuiltinFunc, len(args)))
					return nil, nil, nil, false
				}

				if args[0].Const != nil && argts[0].Main == shaderir.None {
					switch callee.BuiltinFunc {
					case shaderir.Abs, shaderir.Sign:
						if args[0].Const.Kind() == gconstant.Int {
							argts[0] = shaderir.Type{Main: shaderir.Int}
						}
						if args[0].Const.Kind() == gconstant.Float {
							argts[0] = shaderir.Type{Main: shaderir.Float}
						}
					default:
						// If the argument is a non-typed constant value, treat this as a float value (#1874).
						if gconstant.ToFloat(args[0].Const).Kind() != gconstant.Unknown {
							args[0].Const = gconstant.ToFloat(args[0].Const)
							argts[0] = shaderir.Type{Main: shaderir.Float}
						}
					}
				}
				switch callee.BuiltinFunc {
				case shaderir.Transpose:
					if !argts[0].IsMatrix() {
						cs.addError(argPositions[0], fmt.Sprintf("cannot use %s as mat2, mat3, or mat4 value in %s", argts[0].String(), argumentName(string(callee.BuiltinFunc), 0, len(args))))
						return nil, nil, nil, false
					}
				case shaderir.Abs, shaderir.Sign:
					if argts[0].Main != shaderir.Float && !argts[0].IsFloatVector() && argts[0].Main != shaderir.Int && !argts[0].IsIntVector() {
						cs.addError(argPositions[0], fmt.Sprintf("cannot use %s as float, vecN, int, or ivecN value in %s", argts[0].String(), argumentName(string(callee.BuiltinFunc), 0, len(args))))
						return nil, nil, nil, false
					}
				default:
					if argts[0].Main != shaderir.Float && !argts[0].IsFloatVector() {
						cs.addError(argPositions[0], fmt.Sprintf("cannot use %s as float, vec2, vec3, or vec4 value in %s", argts[0].String(), argumentName(string(callee.BuiltinFunc), 0, len(args))))
						return nil, nil, nil, false
					}
				}
				if callee.BuiltinFunc == shaderir.Length {
					finalType = shaderir.Type{Main: shaderir.Float}
				} else {
					finalType = argts[0]
				}
			}
			return []shaderir.Expr{
				{
					Type:  shaderir.Call,
					Exprs: append([]shaderir.Expr{callee}, args...),
				},
			}, []shaderir.Type{finalType}, stmts, true
		}

		f := cs.funcs[callee.Index]

		if len(f.ir.InParams) < len(args) {
			cs.addError(argCountErrorPos(e, argPositions, len(f.ir.InParams)), fmt.Sprintf("too many arguments in call to %s", e.Fun))
			return nil, nil, nil, false
		}
		if len(f.ir.InParams) > len(args) {
			cs.addError(argCountErrorPos(e, argPositions, len(f.ir.InParams)), fmt.Sprintf("not enough arguments in call to %s", e.Fun))
			return nil, nil, nil, false
		}

		for i, p := range f.ir.InParams {
			if !canAssign(&p, &argts[i], args[i].Const) {
				cs.addError(argPositions[i], fmt.Sprintf("cannot use type %s as type %s in %s", typeString(argts[i], args[i].Const), p.String(), argumentName(f.name, i, len(args))))
				return nil, nil, nil, false
			}

			if args[i].Const != nil {
				switch p.Main {
				case shaderir.Int:
					args[i].Const = gconstant.ToInt(args[i].Const)
					argts[i] = shaderir.Type{Main: shaderir.Int}
				case shaderir.Float:
					args[i].Const = gconstant.ToFloat(args[i].Const)
					argts[i] = shaderir.Type{Main: shaderir.Float}
				}
			}
		}

		var outParams []int
		for _, p := range f.ir.OutParams {
			idx := block.totalLocalVariableCount()
			block.vars = append(block.vars, variable{
				typ: p,
			})
			args = append(args, shaderir.Expr{
				Type:  shaderir.LocalVariable,
				Index: idx,
			})
			outParams = append(outParams, idx)
		}

		if t := f.ir.Return; t.Main != shaderir.None {
			if len(outParams) != 0 {
				cs.addError(e.Pos(), fmt.Sprintf("a function returning value cannot have out-params so far: %s", e.Fun))
				return nil, nil, nil, false
			}

			// The actual expression here is just a local variable that includes the result of the
			// function call.
			return []shaderir.Expr{
				{
					Type:  shaderir.Call,
					Exprs: append([]shaderir.Expr{callee}, args...),
				},
			}, []shaderir.Type{t}, stmts, true
		}

		// Even if the function doesn't return anything, calling the function should be done earlier to keep
		// the evaluation order.
		stmts = append(stmts, shaderir.Stmt{
			Type: shaderir.ExprStmt,
			Exprs: []shaderir.Expr{
				{
					Type:  shaderir.Call,
					Exprs: append([]shaderir.Expr{callee}, args...),
				},
			},
		})

		if len(outParams) == 0 {
			// TODO: Is this an error?
		}

		// These local-variable expressions are used by callers of an outside function.
		var exprs []shaderir.Expr
		for _, p := range outParams {
			exprs = append(exprs, shaderir.Expr{
				Type:  shaderir.LocalVariable,
				Index: p,
			})
		}
		return exprs, f.ir.OutParams, stmts, true

	case *ast.Ident:
		if e.Name == "_" {
			// In the context where a local variable is marked as used, any expression must have its
			// meaning. Then, a blank identifier is not available there.
			if markLocalVariableUsed {
				cs.addError(e.Pos(), "cannot use _ as value")
				return nil, nil, nil, false
			}
			return []shaderir.Expr{
				{
					Type: shaderir.Blank,
				},
			}, []shaderir.Type{{}}, nil, true
		}
		expr, t, ok := cs.parseIdent(block, e, markLocalVariableUsed)
		if !ok {
			return nil, nil, nil, false
		}
		if expr.Type == shaderir.FunctionExpr || expr.Type == shaderir.BuiltinFuncExpr {
			cs.addError(e.Pos(), fmt.Sprintf("function %s is used as a value without a call", e.Name))
			return nil, nil, nil, false
		}
		return []shaderir.Expr{expr}, []shaderir.Type{t}, nil, true

	case *ast.ParenExpr:
		return cs.parseExpr(block, fname, e.X, markLocalVariableUsed)

	case *ast.SelectorExpr:
		exprs, types, stmts, ok := cs.parseExpr(block, fname, e.X, true)
		if !ok {
			return nil, nil, nil, false
		}
		if len(exprs) != 1 {
			cs.addError(e.Pos(), fmt.Sprintf("multiple-value context is not available at a selector: %s", e.X))
			return nil, nil, nil, false
		}

		if len(types) == 0 || !isValidSwizzling(e.Sel.Name, types[0]) {
			cs.addError(e.Sel.Pos(), fmt.Sprintf("unexpected swizzling: %s", e.Sel.Name))
			return nil, nil, nil, false
		}

		var t shaderir.Type
		switch types[0].Main {
		case shaderir.Vec2, shaderir.Vec3, shaderir.Vec4:
			switch len(e.Sel.Name) {
			case 1:
				t.Main = shaderir.Float
			case 2:
				t.Main = shaderir.Vec2
			case 3:
				t.Main = shaderir.Vec3
			case 4:
				t.Main = shaderir.Vec4
			}
		case shaderir.IVec2, shaderir.IVec3, shaderir.IVec4:
			switch len(e.Sel.Name) {
			case 1:
				t.Main = shaderir.Int
			case 2:
				t.Main = shaderir.IVec2
			case 3:
				t.Main = shaderir.IVec3
			case 4:
				t.Main = shaderir.IVec4
			}
		}
		if t.Equal(&shaderir.Type{}) {
			cs.addError(e.Sel.Pos(), fmt.Sprintf("unexpected swizzling: %s", e.Sel.Name))
			return nil, nil, nil, false
		}
		swizzling, set := normalizeSwizzling(e.Sel.Name)
		return []shaderir.Expr{
			{
				Type: shaderir.FieldSelector,
				Exprs: []shaderir.Expr{
					exprs[0],
					{
						Type:         shaderir.SwizzlingExpr,
						Swizzling:    swizzling,
						SwizzlingSet: set,
					},
				},
			},
		}, []shaderir.Type{t}, stmts, true

	case *ast.UnaryExpr:
		exprs, ts, stmts, ok := cs.parseExpr(block, fname, e.X, markLocalVariableUsed)
		if !ok {
			return nil, nil, nil, false
		}
		if len(exprs) != 1 {
			cs.addError(e.Pos(), fmt.Sprintf("multiple-value context is not available at a unary operator: %s", e.X))
			return nil, nil, nil, false
		}
		if len(ts) == 0 {
			cs.addError(e.Pos(), fmt.Sprintf("unexpected unary operator: %s", e.X))
			return nil, nil, nil, false
		}
		if exprs[0].Type == shaderir.Blank {
			cs.addError(e.Pos(), "cannot use _ as value")
			return nil, nil, nil, false
		}

		if exprs[0].Const != nil {
			// go/constant.UnaryOp panics when the operator is not defined on the constant's kind.
			var valid bool
			switch e.Op {
			case token.ADD, token.SUB:
				valid = exprs[0].Const.Kind() == gconstant.Int || exprs[0].Const.Kind() == gconstant.Float
			case token.NOT:
				valid = exprs[0].Const.Kind() == gconstant.Bool
			case token.XOR:
				valid = exprs[0].Const.Kind() == gconstant.Int
			}
			if !valid {
				cs.addError(e.Pos(), fmt.Sprintf("invalid operation: operator %s not defined on %s", e.Op, exprs[0].Const.String()))
				return nil, nil, nil, false
			}
			v := gconstant.UnaryOp(e.Op, exprs[0].Const, 0)
			// Use the original type as it is.
			// Keep the type untyped if the original expression is untyped (#2705).
			return []shaderir.Expr{
				{
					Type:  shaderir.NumberExpr,
					Const: v,
				},
			}, ts[:1], stmts, true
		}

		var op shaderir.Op
		switch e.Op {
		case token.ADD:
			op = shaderir.Add
		case token.SUB:
			op = shaderir.Sub
		case token.NOT:
			op = shaderir.NotOp
		case token.XOR:
			op = shaderir.ComplementOp
		default:
			cs.addError(e.Pos(), fmt.Sprintf("unexpected operator: %s", e.Op))
			return nil, nil, nil, false
		}

		var valid bool
		switch e.Op {
		case token.ADD, token.SUB:
			valid = ts[0].Main == shaderir.Int || ts[0].Main == shaderir.Float || ts[0].IsIntVector() || ts[0].IsFloatVector() || ts[0].IsMatrix()
		case token.NOT:
			valid = ts[0].Main == shaderir.Bool
		case token.XOR:
			valid = ts[0].Main == shaderir.Int || ts[0].IsIntVector()
		}
		if !valid {
			cs.addError(e.Pos(), fmt.Sprintf("invalid operation: operator %s not defined on %s", e.Op, ts[0].String()))
			return nil, nil, nil, false
		}
		return []shaderir.Expr{
			{
				Type:  shaderir.Unary,
				Op:    op,
				Exprs: exprs,
			},
		}, ts[:1], stmts, true

	case *ast.CompositeLit:
		var t shaderir.Type
		var ok bool
		if at, isArray := e.Type.(*ast.ArrayType); isArray && isEllipsis(at.Len) {
			// The length of a [...] array is the number of the elements.
			t, ok = cs.parseArrayType(block, fname, at, int64(len(e.Elts)))
		} else {
			t, ok = cs.parseType(block, fname, e.Type)
		}
		if !ok {
			return nil, nil, nil, false
		}
		if t.Main != shaderir.Array {
			cs.addError(e.Pos(), fmt.Sprintf("invalid composite literal type %s", t.String()))
			return nil, nil, nil, false
		}
		if t.Length < len(e.Elts) {
			// KeyValueExpr is not supported yet. Just compare the length.
			cs.addError(e.Elts[t.Length].Pos(), fmt.Sprintf("too many values in %s literal", t.String()))
			return nil, nil, nil, false
		}

		idx := block.totalLocalVariableCount()
		block.vars = append(block.vars, variable{
			typ: t,
		})

		var stmts []shaderir.Stmt
		for i, e := range e.Elts {
			exprs, ets, ss, ok := cs.parseExpr(block, fname, e, markLocalVariableUsed)
			if !ok {
				return nil, nil, nil, false
			}
			if len(exprs) != 1 || len(ets) != 1 {
				cs.addError(e.Pos(), "multiple-value context is not available at a composite literal")
				return nil, nil, nil, false
			}

			expr := exprs[0]
			if expr.Const == nil {
				if !canAssign(&t.Sub[0], &ets[0], expr.Const) {
					cs.addError(e.Pos(), fmt.Sprintf("cannot use type %s as type %s in array literal", ets[0].String(), t.Sub[0].String()))
					return nil, nil, nil, false
				}
			} else {
				switch t.Sub[0].Main {
				case shaderir.Bool:
					if expr.Const.Kind() != gconstant.Bool {
						cs.addError(e.Pos(), fmt.Sprintf("cannot convert %s to type bool", expr.Const.String()))
						return nil, nil, nil, false
					}
				case shaderir.Int:
					if !canTruncateToInteger(expr.Const) {
						cs.addError(e.Pos(), fmt.Sprintf("constant %s truncated to integer", expr.Const.String()))
						return nil, nil, nil, false
					}
					expr.Const = gconstant.ToInt(expr.Const)
				case shaderir.Float:
					if !canTruncateToFloat(expr.Const) {
						cs.addError(e.Pos(), fmt.Sprintf("constant %s truncated to float", expr.Const.String()))
						return nil, nil, nil, false
					}
					expr.Const = gconstant.ToFloat(expr.Const)
				default:
					cs.addError(e.Pos(), fmt.Sprintf("constant %s cannot be used for the array type %s", expr.Const.String(), t.String()))
					return nil, nil, nil, false
				}
			}

			stmts = append(stmts, ss...)
			stmts = append(stmts, shaderir.Stmt{
				Type: shaderir.Assign,
				Exprs: []shaderir.Expr{
					{
						Type: shaderir.Index,
						Exprs: []shaderir.Expr{
							{
								Type:  shaderir.LocalVariable,
								Index: idx,
							},
							{
								Type:  shaderir.NumberExpr,
								Const: gconstant.MakeInt64(int64(i)),
							},
						},
					},
					expr,
				},
			})
		}

		return []shaderir.Expr{
			{
				Type:  shaderir.LocalVariable,
				Index: idx,
			},
		}, []shaderir.Type{t}, stmts, true

	case *ast.IndexExpr:
		var stmts []shaderir.Stmt

		// Parse the index first
		exprs, its, ss, ok := cs.parseExpr(block, fname, e.Index, true)
		if !ok {
			return nil, nil, nil, false
		}
		stmts = append(stmts, ss...)

		if len(exprs) != 1 || len(its) != 1 {
			cs.addError(e.Index.Pos(), "multiple-value context is not available at an index expression")
			return nil, nil, nil, false
		}
		idx := exprs[0]
		if idx.Const != nil {
			if !cs.forceToInt(e.Index, &idx) {
				return nil, nil, nil, false
			}
		} else if its[0].Main != shaderir.Int {
			cs.addError(e.Index.Pos(), fmt.Sprintf("index must be int but %s", its[0].String()))
			return nil, nil, nil, false
		}

		exprs, ts, ss, ok := cs.parseExpr(block, fname, e.X, markLocalVariableUsed)
		if !ok {
			return nil, nil, nil, false
		}
		stmts = append(stmts, ss...)
		if len(exprs) != 1 {
			cs.addError(e.Pos(), "multiple-value context is not available at an index expression")
			return nil, nil, nil, false
		}
		if len(ts) == 0 {
			cs.addError(e.Pos(), "unexpected index expression")
			return nil, nil, nil, false
		}
		x := exprs[0]
		t := ts[0]

		// Check the length only when the index is a constant.
		if idx.Const != nil {
			var length int
			switch {
			case t.Main == shaderir.Array:
				length = t.Length
			case t.IsFloatVector() || t.IsIntVector():
				length = t.VectorElementCount()
			case t.IsMatrix():
				length = t.MatrixSize()
			default:
				cs.addError(e.Pos(), fmt.Sprintf("index operator cannot be applied to the type %s", typeString(t, x.Const)))
				return nil, nil, nil, false
			}
			v, ok := gconstant.Int64Val(gconstant.ToInt(idx.Const))
			if !ok {
				cs.addError(e.Index.Pos(), fmt.Sprintf("constant %s cannot be used as an index", idx.Const.String()))
				return nil, nil, nil, false
			}
			if v < 0 || int(v) >= length {
				cs.addError(e.Index.Pos(), fmt.Sprintf("index out of range: %d", v))
				return nil, nil, nil, false
			}
		}

		var typ shaderir.Type
		switch t.Main {
		case shaderir.Vec2, shaderir.Vec3, shaderir.Vec4:
			typ = shaderir.Type{Main: shaderir.Float}
		case shaderir.IVec2, shaderir.IVec3, shaderir.IVec4:
			typ = shaderir.Type{Main: shaderir.Int}
		case shaderir.Mat2:
			typ = shaderir.Type{Main: shaderir.Vec2}
		case shaderir.Mat3:
			typ = shaderir.Type{Main: shaderir.Vec3}
		case shaderir.Mat4:
			typ = shaderir.Type{Main: shaderir.Vec4}
		case shaderir.Array:
			typ = t.Sub[0]
		default:
			cs.addError(e.Pos(), fmt.Sprintf("index operator cannot be applied to the type %s", typeString(t, x.Const)))
			return nil, nil, nil, false
		}

		return []shaderir.Expr{
			{
				Type: shaderir.Index,
				Exprs: []shaderir.Expr{
					x,
					idx,
				},
			},
		}, []shaderir.Type{typ}, stmts, true

	default:
		cs.addError(e.Pos(), fmt.Sprintf("expression not implemented: %#v", e))
	}
	return nil, nil, nil, false
}

// parseIdent resolves a non-blank identifier in the scope of block.
//
// A function name resolves to an expression without a type.
func (cs *compileState) parseIdent(block *block, e *ast.Ident, markLocalVariableUsed bool) (shaderir.Expr, shaderir.Type, bool) {
	if i, t, ok := block.findLocalVariable(e.Name, markLocalVariableUsed); ok {
		return shaderir.Expr{
			Type:  shaderir.LocalVariable,
			Index: i,
		}, t, true
	}
	if c, ok := block.findConstant(e.Name); ok {
		return shaderir.Expr{
			Type:  shaderir.NumberExpr,
			Const: c.value,
		}, c.typ, true
	}
	if i, ok := cs.findFunction(e.Name); ok {
		return shaderir.Expr{
			Type:  shaderir.FunctionExpr,
			Index: i,
		}, shaderir.Type{}, true
	}
	if i, ok := cs.findUniformVariable(e.Name); ok {
		return shaderir.Expr{
			Type:  shaderir.UniformVariable,
			Index: i,
		}, cs.ir.Uniforms[i], true
	}
	if f, ok := shaderir.ParseBuiltinFunc(e.Name); ok {
		return shaderir.Expr{
			Type:        shaderir.BuiltinFuncExpr,
			BuiltinFunc: f,
		}, shaderir.Type{}, true
	}
	if m := textureVariableRe.FindStringSubmatch(e.Name); m != nil {
		i, _ := strconv.Atoi(m[1])
		if i >= cs.ir.TextureCount {
			cs.addError(e.Pos(), fmt.Sprintf("texture index out of range: %s", e.Name))
			return shaderir.Expr{}, shaderir.Type{}, false
		}
		return shaderir.Expr{
			Type:  shaderir.TextureVariable,
			Index: i,
		}, shaderir.Type{Main: shaderir.Texture}, true
	}
	if e.Name == "true" || e.Name == "false" {
		return shaderir.Expr{
			Type:  shaderir.NumberExpr,
			Const: gconstant.MakeBool(e.Name == "true"),
		}, shaderir.Type{Main: shaderir.Bool}, true
	}
	cs.addError(e.Pos(), fmt.Sprintf("unexpected identifier: %s", e.Name))
	return shaderir.Expr{}, shaderir.Type{}, false
}

// parseCallee resolves the callee of a call expression to a function expression.
func (cs *compileState) parseCallee(block *block, e ast.Expr) (shaderir.Expr, bool) {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return cs.parseCallee(block, e.X)
	case *ast.Ident:
		if e.Name == "_" {
			cs.addError(e.Pos(), "cannot use _ as value")
			return shaderir.Expr{}, false
		}
		expr, _, ok := cs.parseIdent(block, e, false)
		if !ok {
			return shaderir.Expr{}, false
		}
		if expr.Type != shaderir.FunctionExpr && expr.Type != shaderir.BuiltinFuncExpr {
			cs.addError(e.Pos(), fmt.Sprintf("function callee must be a function name but %s", e.Name))
			return shaderir.Expr{}, false
		}
		return expr, true
	}
	cs.addError(e.Pos(), fmt.Sprintf("function callee must be a function name but %s", e))
	return shaderir.Expr{}, false
}

// normalizeSwizzling returns s spelled in the xyzw set, and the set s is written in.
// s must be a valid swizzle.
func normalizeSwizzling(s string) (string, shaderir.SwizzlingSet) {
	var set shaderir.SwizzlingSet
	switch s[0] {
	case 'x', 'y', 'z', 'w':
		set = shaderir.SwizzlingSetXYZW
	case 'r', 'g', 'b', 'a':
		set = shaderir.SwizzlingSetRGBA
	case 's', 't', 'p', 'q':
		set = shaderir.SwizzlingSetSTPQ
	}
	return strings.Map(func(r rune) rune {
		switch r {
		case 'r', 's':
			return 'x'
		case 'g', 't':
			return 'y'
		case 'b', 'p':
			return 'z'
		case 'a', 'q':
			return 'w'
		default:
			return r
		}
	}, s), set
}

func isValidSwizzling(swizzling string, t shaderir.Type) bool {
	if !shaderir.IsValidSwizzling(swizzling) {
		return false
	}

	switch t.Main {
	case shaderir.Vec2, shaderir.IVec2:
		return !strings.ContainsAny(swizzling, "zwbapq")
	case shaderir.Vec3, shaderir.IVec3:
		return !strings.ContainsAny(swizzling, "waq")
	case shaderir.Vec4, shaderir.IVec4:
		return true
	default:
		return false
	}
}

func resolveConstKind(exprs []shaderir.Expr, ts []shaderir.Type) (kind gconstant.Kind, allConsts bool) {
	if len(exprs) != len(ts) {
		panic("not reached")
	}

	allConsts = true
	for _, expr := range exprs {
		if expr.Const == nil {
			allConsts = false
		}
	}

	if !allConsts {
		for _, t := range ts {
			if t.Main == shaderir.None {
				continue
			}
			if t.Main == shaderir.Float {
				return gconstant.Float, false
			}
			if t.Main == shaderir.Int {
				return gconstant.Int, false
			}
			return gconstant.Unknown, false
		}
	}

	kind = gconstant.Unknown
	for _, t := range ts {
		switch t.Main {
		case shaderir.None:
			continue
		case shaderir.Int:
			switch kind {
			case gconstant.Unknown:
				kind = gconstant.Int
			case gconstant.Int:
			case gconstant.Float:
				return gconstant.Unknown, true
			}
		case shaderir.Float:
			switch kind {
			case gconstant.Unknown:
				kind = gconstant.Float
			case gconstant.Int:
				return gconstant.Unknown, true
			case gconstant.Float:
			}
		}
	}

	if kind != gconstant.Unknown {
		return kind, true
	}

	// Prefer floats over integers for non-typed constant values.
	// For example, max(1.0, 1) should return a float value.
	for _, expr := range exprs {
		if expr.Const.Kind() == gconstant.Float {
			return gconstant.Float, true
		}
	}

	return gconstant.Int, true
}
