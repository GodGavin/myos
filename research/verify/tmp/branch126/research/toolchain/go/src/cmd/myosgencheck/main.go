// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"cmd/myoscore"
	"errors"
	"fmt"
)

func must(ok bool, msg string) {
	if !ok {
		panic(msg)
	}
}

func main() {
	m := myoscore.NewGenerationManager()
	g1 := m.Add("gen1")
	g2 := m.Add("gen2")
	must(g1.State() == myoscore.GenReady && g2.State() == myoscore.GenReady, "new generation not Ready")
	must(m.Activate(g1.ID) == nil, "activate gen1 failed")
	oldRef, err := m.Acquire()
	must(err == nil && oldRef.ID == g1.ID, "acquire gen1 failed")
	must(m.Switch(g2.ID) == nil, "switch gen2 failed")
	st, _ := m.State(g1.ID)
	must(st == myoscore.GenDraining, "old generation not Draining")
	must(errors.Is(m.Retire(g1.ID), myoscore.ErrGenBusy), "retire with live ref must be Busy")
	must(m.Rollback() == nil, "rollback failed")
	must(m.Current() == g1.ID, "rollback did not select gen1")
	must(m.Switch(g2.ID) == nil, "switch back to gen2 failed")
	m.Release(oldRef)
	must(m.Drain(g1.ID) == nil, "drain gen1 failed")
	must(m.Retire(g1.ID) == nil, "retire drained gen1 failed")
	ref2, err := m.Acquire()
	must(err == nil && ref2.ID == g2.ID, "acquire gen2 failed")
	must(errors.Is(m.Drain(g2.ID), myoscore.ErrGenState), "drain active gen2 must fail")
	m.Release(ref2)
	must(errors.Is(m.Retire(g2.ID), myoscore.ErrGenState), "retire active gen2 must fail")
	g3 := m.Add("gen3")
	must(m.Activate(g3.ID) == nil, "activate gen3 failed")
	must(m.Retire(g2.ID) == nil, "retire drained gen2 failed")
	must(errors.Is(m.Rollback(), myoscore.ErrGenState), "rollback to retired gen2 must fail")
	// Named route table: two routes can share a generation, switch
	// independently, roll back, drain and retire without cross-route bugs.
	m2 := myoscore.NewGenerationManager()
	r1 := m2.Add("route-r1")
	r2 := m2.Add("route-r2")
	r3 := m2.Add("route-r3")
	if err := m2.SetRoute("a", r1.ID); err != nil {
		panic(err)
	}
	if err := m2.SetRoute("b", r2.ID); err != nil {
		panic(err)
	}
	ra, err := m2.AcquireRoute("a")
	must(err == nil && ra.ID == r1.ID, "acquire route a r1")
	rb, err := m2.AcquireRoute("b")
	must(err == nil && rb.ID == r2.ID, "acquire route b r2")
	if err := m2.SwitchRoute("a", r2.ID); err != nil {
		panic(err)
	}
	must(errors.Is(m2.Retire(r1.ID), myoscore.ErrGenBusy), "r1 must be busy while route a holds ref")
	if st, _ := m2.State(r2.ID); st != myoscore.GenActive {
		panic("r2 must stay active while shared by routes")
	}
	if err := m2.SwitchRoute("b", r3.ID); err != nil {
		panic(err)
	}
	if st, _ := m2.State(r2.ID); st != myoscore.GenActive {
		panic("r2 must stay active while route a references it")
	}
	if err := m2.RollbackRoute("a"); err != nil {
		panic(err)
	}
	if st, _ := m2.State(r2.ID); st != myoscore.GenDraining {
		panic("r2 must drain after route a rolls back")
	}
	m2.Release(ra)
	m2.Release(rb)
	if err := m2.Drain(r2.ID); err != nil {
		panic(err)
	}
	if err := m2.Retire(r2.ID); err != nil {
		panic(err)
	}
	if err := m2.RollbackRoute("b"); !errors.Is(err, myoscore.ErrGenState) {
		panic("rollback to retired r2 must be rejected")
	}
	must(m2.Current() == 0, "default route should remain unset")
	fmt.Println("myosgen-ok")
}
