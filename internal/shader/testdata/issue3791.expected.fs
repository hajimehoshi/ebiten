uniform int U0;
in vec2 V0;
in vec4 V1;

void F0(in int l0, in ivec2 l1, out int l2, out ivec2 l3);
void F1(in int l0, in int l1, in ivec2 l2, in ivec2 l3, out int l4, out ivec2 l5);
void F2(in int l0, in int l1, in ivec2 l2, in ivec2 l3, out int l4, out ivec2 l5);
void F3(in int l0, in ivec2 l1, in ivec2 l2, out int l3, out ivec2 l4);
vec4 F4(in vec4 l0, in vec2 l1, in vec4 l2);

void F0(in int l0, in ivec2 l1, out int l2, out ivec2 l3) {
	int l4 = 0;
	ivec2 l5 = ivec2(0);
	l4 = int(0);
	l4 = (l4) + ((l0) >> (31));
	l5 = ivec2(0);
	l5 = (l5) + ((l1) >> (31));
	l0 = int(0);
	l1 = (l1) >> (31);
	l2 = (l4) + (l0);
	l3 = (l5) + (l1);
	return;
}

void F1(in int l0, in int l1, in ivec2 l2, in ivec2 l3, out int l4, out ivec2 l5) {
	int l6 = 0;
	ivec2 l7 = ivec2(0);
	ivec2 l8 = ivec2(0);
	l6 = (((l1) < (0)) || ((l1) > (31))) ? (0) : ((l0) << (l1));
	l6 = (l6) + ((l0) >> ((((l1) < (0)) || ((l1) > (31))) ? (31) : (l1)));
	l7 = (((l1) < (0)) || ((l1) > (31))) ? (ivec2(0)) : ((l2) << (l1));
	l7 = (l7) + ((l2) >> ((((l1) < (0)) || ((l1) > (31))) ? (31) : (l1)));
	l8 = ivec2(((((l3).x) < (0)) || (((l3).x) > (31))) ? (0) : (((l2).x) << ((l3).x)), ((((l3).y) < (0)) || (((l3).y) > (31))) ? (0) : (((l2).y) << ((l3).y)));
	l8 = (l8) + (ivec2(((l2).x) >> (((((l3).x) < (0)) || (((l3).x) > (31))) ? (31) : ((l3).x)), ((l2).y) >> (((((l3).y) < (0)) || (((l3).y) > (31))) ? (31) : ((l3).y))));
	l0 = (((l1) < (0)) || ((l1) > (31))) ? (0) : ((l0) << (l1));
	l0 = (l0) >> ((((l1) < (0)) || ((l1) > (31))) ? (31) : (l1));
	l2 = ivec2(((((l3).x) < (0)) || (((l3).x) > (31))) ? (0) : (((l2).x) << ((l3).x)), ((((l3).y) < (0)) || (((l3).y) > (31))) ? (0) : (((l2).y) << ((l3).y)));
	l2 = ivec2(((l2).x) >> (((((l3).x) < (0)) || (((l3).x) > (31))) ? (31) : ((l3).x)), ((l2).y) >> (((((l3).y) < (0)) || (((l3).y) > (31))) ? (31) : ((l3).y)));
	l4 = (l6) + (l0);
	l5 = ((l7) + (l8)) + (l2);
	return;
}

void F2(in int l0, in int l1, in ivec2 l2, in ivec2 l3, out int l4, out ivec2 l5) {
	int l6 = 0;
	ivec2 l7 = ivec2(0);
	ivec2 l8 = ivec2(0);
	ivec2 l9 = ivec2(0);
	l6 = ((l1) == (0)) ? (0) : ((l0) / (l1));
	l6 = (l6) + (((l1) == (0)) ? (0) : (modInt((l0), (l1))));
	l7 = ((l1) == (0)) ? (ivec2(0)) : ((l2) / (l1));
	l7 = (l7) + (((l1) == (0)) ? (ivec2(0)) : (modInt((l2), (l1))));
	l8 = ivec2((((l3).x) == (0)) ? (0) : (((l2).x) / ((l3).x)), (((l3).y) == (0)) ? (0) : (((l2).y) / ((l3).y)));
	l8 = (l8) + (ivec2((((l3).x) == (0)) ? (0) : (modInt(((l2).x), ((l3).x))), (((l3).y) == (0)) ? (0) : (modInt(((l2).y), ((l3).y)))));
	l9 = ivec2((((l3).x) == (0)) ? (0) : ((l0) / ((l3).x)), (((l3).y) == (0)) ? (0) : ((l0) / ((l3).y)));
	l9 = (l9) + (ivec2((((l3).x) == (0)) ? (0) : ((7) / ((l3).x)), (((l3).y) == (0)) ? (0) : ((7) / ((l3).y))));
	l0 = ((l1) == (0)) ? (0) : ((l0) / (l1));
	l0 = ((l1) == (0)) ? (0) : (modInt((l0), (l1)));
	l2 = ((l1) == (0)) ? (ivec2(0)) : ((l2) / (l1));
	l2 = ivec2((((l3).x) == (0)) ? (0) : (modInt(((l2).x), ((l3).x))), (((l3).y) == (0)) ? (0) : (modInt(((l2).y), ((l3).y))));
	l4 = (l6) + (l0);
	l5 = (((l7) + (l8)) + (l9)) + (l2);
	return;
}

void F3(in int l0, in ivec2 l1, in ivec2 l2, out int l3, out ivec2 l4) {
	int l5 = 0;
	ivec2 l6 = ivec2(0);
	int l7 = 0;
	ivec2 l8 = ivec2(0);
	int l9 = 0;
	ivec2 l10 = ivec2(0);
	int l11 = 0;
	ivec2 l12 = ivec2(0);
	int l13 = 0;
	ivec2 l14 = ivec2(0);
	int l15 = 0;
	ivec2 l16 = ivec2(0);
	int l17 = 0;
	int l18 = 0;
	int l19 = 0;
	int l20 = 0;
	int l21 = 0;
	int l22 = 0;
	ivec2 l23 = ivec2(0);
	ivec2 l24 = ivec2(0);
	F0(l0, l1, l5, l6);
	l7 = l5;
	l8 = l6;
	F1(l0, U0, l1, l2, l9, l10);
	l11 = l9;
	l12 = l10;
	F2(l0, U0, l1, l2, l13, l14);
	l15 = l13;
	l16 = l14;
	l17 = U0;
	l18 = U0;
	l19 = ((((l17) < (0)) || ((l17) > (31))) ? (0) : ((l0) << (l17))) + ((l0) >> ((((l18) < (0)) || ((l18) > (31))) ? (31) : (l18)));
	l20 = U0;
	l21 = ((l20) == (0)) ? (0) : ((l0) / (l20));
	l22 = U0;
	l21 = (l21) + (((l22) == (0)) ? (0) : (modInt((l0), (l22))));
	l23 = ivec2(U0, (U0) + (1));
	l24 = ivec2((((l23).x) == (0)) ? (0) : ((l0) / ((l23).x)), (((l23).y) == (0)) ? (0) : ((l0) / ((l23).y)));
	l3 = ((((l7) + (l11)) + (l15)) + (l19)) + (l21);
	l4 = (((l8) + (l12)) + (l16)) + (l24);
	return;
}

vec4 F4(in vec4 l0, in vec2 l1, in vec4 l2) {
	int l3 = 0;
	int l4 = 0;
	ivec2 l5 = ivec2(0);
	int l6 = 0;
	ivec2 l7 = ivec2(0);
	l3 = int((l0).x);
	F3(l3, ivec2(l3), ivec2((l3) + (1), (l3) + (2)), l4, l5);
	l6 = l4;
	l7 = l5;
	return (vec4(float(l6))) + (vec4(float((l7).x)));
}

void main(void) {
	fragColor = F4(gl_FragCoord, V0, V1);
}
