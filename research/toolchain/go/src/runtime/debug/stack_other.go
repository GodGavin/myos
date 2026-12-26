// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !windows

package debug

import (
	"internal/poll"
	"os"
)

func dupCrashFD(f *os.File) (uintptr, error) {
	fd2, _, err := poll.DupCloseOnExec(int(f.Fd()))
	return uintptr(fd2), err
}
