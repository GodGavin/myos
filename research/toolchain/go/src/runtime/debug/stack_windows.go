// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build windows

package debug

import (
	"internal/poll"
	"os"
	"syscall"
)

// dupCrashFD returns a handle that the runtime can write crash output to with
// synchronous WriteFile calls. MyOS opens regular files with
// FILE_FLAG_OVERLAPPED so that os.File uses the runtime IOCP; a synchronous
// WriteFile with a NULL OVERLAPPED on such a handle fails. For regular files,
// reopen the same path synchronously in append mode. Pipes, consoles and other
// non-regular handles are already synchronous, so keep the duplicated handle
// for those.
func dupCrashFD(f *os.File) (uintptr, error) {
	if fi, err := f.Stat(); err == nil && fi.Mode().IsRegular() {
		if h, err := syscall.Open(f.Name(), syscall.O_WRONLY|syscall.O_APPEND|syscall.O_CLOEXEC, 0); err == nil {
			return uintptr(h), nil
		}
	}
	fd2, _, err := poll.DupCloseOnExec(int(f.Fd()))
	return uintptr(fd2), err
}
