package main

var N int

func shiftByConst(x int, v ivec2) (int, ivec2) {
	a := x << 40
	a += x >> 40
	b := v << 40
	b += v >> 40
	x <<= 40
	v >>= 40
	return a + x, b + v
}

func shiftByVar(x int, n int, v ivec2, w ivec2) (int, ivec2) {
	a := x << n
	a += x >> n
	b := v << n
	b += v >> n
	c := v << w
	c += v >> w
	x <<= n
	x >>= n
	v <<= w
	v >>= w
	return a + x, b + c + v
}

func divMod(x int, y int, v ivec2, w ivec2) (int, ivec2) {
	a := x / y
	a += x % y
	b := v / y
	b += v % y
	c := v / w
	c += v % w
	d := x / w
	d += 7 / w
	x /= y
	x %= y
	v /= y
	v %= w
	return a + x, b + c + d + v
}

func results(x int, v ivec2, w ivec2) (int, ivec2) {
	a, b := shiftByConst(x, v)
	c, d := shiftByVar(x, N, v, w)
	e, f := divMod(x, N, v, w)
	g := (x << N) + (x >> N)
	h := x / N
	h += x % N
	k := x / ivec2(N, N+1)
	return a + c + e + g + h, b + d + f + k
}

func Vertex(dstPos vec2, src0Pos vec2, color vec4) (vec4, vec2, vec4) {
	x := int(src0Pos.x)
	r, v := results(x, ivec2(x), ivec2(x+1, x+2))
	return vec4(float(r)), vec2(float(v.x)), color
}

func Fragment(dstPos vec4, src0Pos vec2, color vec4) vec4 {
	x := int(dstPos.x)
	r, v := results(x, ivec2(x), ivec2(x+1, x+2))
	return vec4(float(r)) + vec4(float(v.x))
}
