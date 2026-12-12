struct Uniforms {
	int U0;
};

struct Attributes {
	float2 M0;
	float2 M1;
	float4 M2;
};

struct Varyings {
	float4 Position [[position]];
	float2 M0;
	float4 M1;
};

void F0(constant Uniforms& uniforms, int l0, int2 l1, thread int& l2, thread int2& l3);
void F1(constant Uniforms& uniforms, int l0, int l1, int2 l2, int2 l3, thread int& l4, thread int2& l5);
void F2(constant Uniforms& uniforms, int l0, int l1, int2 l2, int2 l3, thread int& l4, thread int2& l5);
void F3(constant Uniforms& uniforms, int l0, int2 l1, int2 l2, thread int& l3, thread int2& l4);

void F0(constant Uniforms& uniforms, int l0, int2 l1, thread int& l2, thread int2& l3) {
	int l4 = 0;
	int2 l5 = int2(0);
	l4 = static_cast<int>(0);
	l4 = (l4) + ((l0) >> (31));
	l5 = int2(0);
	l5 = (l5) + ((l1) >> (31));
	l0 = static_cast<int>(0);
	l1 = (l1) >> (31);
	l2 = (l4) + (l0);
	l3 = (l5) + (l1);
	return;
}

void F1(constant Uniforms& uniforms, int l0, int l1, int2 l2, int2 l3, thread int& l4, thread int2& l5) {
	int l6 = 0;
	int2 l7 = int2(0);
	int2 l8 = int2(0);
	l6 = (((l1) < (0)) || ((l1) > (31))) ? (0) : ((l0) << (l1));
	l6 = (l6) + ((l0) >> ((((l1) < (0)) || ((l1) > (31))) ? (31) : (l1)));
	l7 = (((l1) < (0)) || ((l1) > (31))) ? (int2(0)) : ((l2) << (l1));
	l7 = (l7) + ((l2) >> ((((l1) < (0)) || ((l1) > (31))) ? (31) : (l1)));
	l8 = int2(((((l3).x) < (0)) || (((l3).x) > (31))) ? (0) : (((l2).x) << ((l3).x)), ((((l3).y) < (0)) || (((l3).y) > (31))) ? (0) : (((l2).y) << ((l3).y)));
	l8 = (l8) + (int2(((l2).x) >> (((((l3).x) < (0)) || (((l3).x) > (31))) ? (31) : ((l3).x)), ((l2).y) >> (((((l3).y) < (0)) || (((l3).y) > (31))) ? (31) : ((l3).y))));
	l0 = (((l1) < (0)) || ((l1) > (31))) ? (0) : ((l0) << (l1));
	l0 = (l0) >> ((((l1) < (0)) || ((l1) > (31))) ? (31) : (l1));
	l2 = int2(((((l3).x) < (0)) || (((l3).x) > (31))) ? (0) : (((l2).x) << ((l3).x)), ((((l3).y) < (0)) || (((l3).y) > (31))) ? (0) : (((l2).y) << ((l3).y)));
	l2 = int2(((l2).x) >> (((((l3).x) < (0)) || (((l3).x) > (31))) ? (31) : ((l3).x)), ((l2).y) >> (((((l3).y) < (0)) || (((l3).y) > (31))) ? (31) : ((l3).y)));
	l4 = (l6) + (l0);
	l5 = ((l7) + (l8)) + (l2);
	return;
}

void F2(constant Uniforms& uniforms, int l0, int l1, int2 l2, int2 l3, thread int& l4, thread int2& l5) {
	int l6 = 0;
	int2 l7 = int2(0);
	int2 l8 = int2(0);
	int2 l9 = int2(0);
	l6 = ((l1) == (0)) ? (0) : ((l0) / (l1));
	l6 = (l6) + (((l1) == (0)) ? (0) : ((l0) % (l1)));
	l7 = ((l1) == (0)) ? (int2(0)) : ((l2) / (l1));
	l7 = (l7) + (((l1) == (0)) ? (int2(0)) : ((l2) % (l1)));
	l8 = int2((((l3).x) == (0)) ? (0) : (((l2).x) / ((l3).x)), (((l3).y) == (0)) ? (0) : (((l2).y) / ((l3).y)));
	l8 = (l8) + (int2((((l3).x) == (0)) ? (0) : (((l2).x) % ((l3).x)), (((l3).y) == (0)) ? (0) : (((l2).y) % ((l3).y))));
	l9 = int2((((l3).x) == (0)) ? (0) : ((l0) / ((l3).x)), (((l3).y) == (0)) ? (0) : ((l0) / ((l3).y)));
	l9 = (l9) + (int2((((l3).x) == (0)) ? (0) : ((7) / ((l3).x)), (((l3).y) == (0)) ? (0) : ((7) / ((l3).y))));
	l0 = ((l1) == (0)) ? (0) : ((l0) / (l1));
	l0 = ((l1) == (0)) ? (0) : ((l0) % (l1));
	l2 = ((l1) == (0)) ? (int2(0)) : ((l2) / (l1));
	l2 = int2((((l3).x) == (0)) ? (0) : (((l2).x) % ((l3).x)), (((l3).y) == (0)) ? (0) : (((l2).y) % ((l3).y)));
	l4 = (l6) + (l0);
	l5 = (((l7) + (l8)) + (l9)) + (l2);
	return;
}

void F3(constant Uniforms& uniforms, int l0, int2 l1, int2 l2, thread int& l3, thread int2& l4) {
	int l5 = 0;
	int2 l6 = int2(0);
	int l7 = 0;
	int2 l8 = int2(0);
	int l9 = 0;
	int2 l10 = int2(0);
	int l11 = 0;
	int2 l12 = int2(0);
	int l13 = 0;
	int2 l14 = int2(0);
	int l15 = 0;
	int2 l16 = int2(0);
	int l17 = 0;
	int l18 = 0;
	int l19 = 0;
	int l20 = 0;
	int l21 = 0;
	int l22 = 0;
	int2 l23 = int2(0);
	int2 l24 = int2(0);
	F0(uniforms, l0, l1, l5, l6);
	l7 = l5;
	l8 = l6;
	F1(uniforms, l0, uniforms.U0, l1, l2, l9, l10);
	l11 = l9;
	l12 = l10;
	F2(uniforms, l0, uniforms.U0, l1, l2, l13, l14);
	l15 = l13;
	l16 = l14;
	l17 = uniforms.U0;
	l18 = uniforms.U0;
	l19 = ((((l17) < (0)) || ((l17) > (31))) ? (0) : ((l0) << (l17))) + ((l0) >> ((((l18) < (0)) || ((l18) > (31))) ? (31) : (l18)));
	l20 = uniforms.U0;
	l21 = ((l20) == (0)) ? (0) : ((l0) / (l20));
	l22 = uniforms.U0;
	l21 = (l21) + (((l22) == (0)) ? (0) : ((l0) % (l22)));
	l23 = int2(uniforms.U0, (uniforms.U0) + (1));
	l24 = int2((((l23).x) == (0)) ? (0) : ((l0) / ((l23).x)), (((l23).y) == (0)) ? (0) : ((l0) / ((l23).y)));
	l3 = ((((l7) + (l11)) + (l15)) + (l19)) + (l21);
	l4 = (((l8) + (l12)) + (l16)) + (l24);
	return;
}

vertex Varyings Vertex(
	uint vid [[vertex_id]],
	const device Attributes* attributes [[buffer(0)]],
	constant Uniforms& uniforms [[buffer(1)]]) {
	Varyings varyings = {};
	int l0 = 0;
	int l1 = 0;
	int2 l2 = int2(0);
	int l3 = 0;
	int2 l4 = int2(0);
	l0 = static_cast<int>((attributes[vid].M1).x);
	F3(uniforms, l0, int2(l0), int2((l0) + (1), (l0) + (2)), l1, l2);
	l3 = l1;
	l4 = l2;
	varyings.Position = float4(static_cast<float>(l3));
	varyings.M0 = float2(static_cast<float>((l4).x));
	varyings.M1 = attributes[vid].M2;
	return varyings;
}

fragment float4 Fragment(
	Varyings varyings [[stage_in]],
	constant Uniforms& uniforms [[buffer(0)]],
	bool front_facing [[front_facing]]) {
	int l0 = 0;
	int l1 = 0;
	int2 l2 = int2(0);
	int l3 = 0;
	int2 l4 = int2(0);
	l0 = static_cast<int>((varyings.Position).x);
	F3(uniforms, l0, int2(l0), int2((l0) + (1), (l0) + (2)), l1, l2);
	l3 = l1;
	l4 = l2;
	return (float4(static_cast<float>(l3))) + (float4(static_cast<float>((l4).x)));
}
