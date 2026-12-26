// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !linux || !amd64

package poll

// uringFileCandidate reports whether the descriptor is a regular file that can
// use the io_uring backend. On non-linux/amd64 platforms the backend is not
// implemented and the regular blocking path is used.
func uringFileCandidate(fd int) bool { return false }

func cancelUringOps(fd int) {}

func MyOSUringCancelSelfTest() (bool, error) { return false, nil }

func MyOSUringReadCancelSelfTest() (bool, error) { return false, nil }


func (fd *FD) uringRead(p []byte, off int64) (int, error, bool) {
	return 0, nil, false
}

func (fd *FD) uringWrite(p []byte, off int64) (int, error, bool) {
	return 0, nil, false
}
