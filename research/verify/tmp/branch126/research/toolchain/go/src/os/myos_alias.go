// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package os

// MyOSDirInfo aliases the unexported directory-info type so the MyOS host
// loader can obtain the canonical host type descriptor for modules whose
// inlined os package code references *os.dirInfo.
type MyOSDirInfo = dirInfo
