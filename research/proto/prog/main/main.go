package main

import (
	"fmt"
	"myos/host"
	"myos/mod3"
)

func main() {
	fmt.Println(host.Add(1, 2), mod3.CallHost())
}
