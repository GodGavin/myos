package main

import (
	"myos/host"
	_ "unsafe"
)

//go:linkname hostDone myos/host.Done
func hostDone()

var _ = host.Done

func main() { hostDone() }
