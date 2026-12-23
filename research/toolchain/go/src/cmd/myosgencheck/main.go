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
	fmt.Println("myosgen-ok")
}
