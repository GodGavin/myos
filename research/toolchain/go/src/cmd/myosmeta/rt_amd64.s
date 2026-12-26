// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build windows

#include "textflag.h"
#include "funcdata.h"

// func callAdd(fn uintptr, a, b int) int
TEXT ·callAdd(SB), $32-32
	NO_LOCAL_POINTERS
	MOVQ fn+0(FP), CX
	MOVQ a+8(FP), AX
	MOVQ b+16(FP), BX
	CALL CX
	MOVQ AX, ret+24(FP)
	RET
