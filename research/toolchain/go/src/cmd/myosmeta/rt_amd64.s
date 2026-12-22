//go:build windows

#include "textflag.h"

// func callAdd(fn uintptr, a, b int) int
TEXT ·callAdd(SB), NOSPLIT, $0-32
	MOVQ fn+0(FP), CX
	MOVQ a+8(FP), AX
	MOVQ b+16(FP), BX
	CALL CX
	MOVQ AX, ret+24(FP)
	RET
