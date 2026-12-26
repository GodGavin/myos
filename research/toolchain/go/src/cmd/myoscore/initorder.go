// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package myoscore

import "strings"

// InitSymbol is the minimal symbol view used for module init-task ordering.
type InitSymbol struct {
	Name    string
	Section uint32
	Offset  uint64
	Size    uint64
}

// InitReloc is the minimal relocation view used for module init-task
// dependency ordering (R_INITORDER, type 99).
type InitReloc struct {
	Section  uint32
	Offset   uint64
	Typ      uint32
	SymIndex uint32
}

// InitTaskOrder returns the indices of <pkg>..inittask symbols in dependency
// order. R_INITORDER relocations inside a task point at the task it depends
// on; the order is a DFS post-order over those edges.
func InitTaskOrder(syms []InitSymbol, relocs []InitReloc) []int {
	taskSet := map[int]bool{}
	var taskSyms []int
	for i, s := range syms {
		if s.Section == 1 && strings.HasSuffix(s.Name, "..inittask") {
			taskSet[i] = true
			taskSyms = append(taskSyms, i)
		}
	}
	if len(taskSyms) == 0 {
		return nil
	}
	deps := map[int][]int{}
	for _, r := range relocs {
		// R_INITORDER is reloc type 99 in Go 1.26 and 102 in Go 1.27.
		if typ := r.Typ & 0x7fff; (typ != 99 && typ != 102) || r.SymIndex == 0xffffffff || int(r.SymIndex) >= len(syms) || r.Section != 1 {
			continue
		}
		for _, ti := range taskSyms {
			s := syms[ti]
			if r.Offset >= s.Offset && r.Offset < s.Offset+s.Size {
				deps[ti] = append(deps[ti], int(r.SymIndex))
				break
			}
		}
	}
	seen := map[int]bool{}
	var order []int
	var visit func(int)
	visit = func(ti int) {
		if seen[ti] {
			return
		}
		seen[ti] = true
		for _, d := range deps[ti] {
			if taskSet[d] {
				visit(d)
			}
		}
		order = append(order, ti)
	}
	for _, ti := range taskSyms {
		visit(ti)
	}
	return order
}
