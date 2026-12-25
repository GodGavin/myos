package main

import (
	"fmt"
	"myos/host"
	"myos/mod10"
)

func main() {
	host.Set(0)
	fmt.Println("host-set", host.SetValue, "get", mod10.Get())
}
