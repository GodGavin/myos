// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package poll

// MyOSAsyncFiles enables the MyOS asynchronous regular-file I/O backend for
// files opened after it is set: io_uring on Linux/amd64 and
// FILE_FLAG_OVERLAPPED + runtime IOCP on Windows. The MyOS host loader sets it
// at startup so module file I/O (which calls the host standard library) is
// truly asynchronous. Go's own tools and tests leave it false so they keep
// upstream synchronous regular-file semantics: no go-build copy+exec ETXTBSY
// races from io_uring, and on Windows no pollable regular files/deadline
// support or missing FILE_SYNCHRONOUS_IO mode bits that upstream os tests
// assert.
var MyOSAsyncFiles bool
