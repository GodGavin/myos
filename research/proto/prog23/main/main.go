package main

import (
	"fmt"
	"syscall"

	"myos/mod23"
)

func main() {
	fmt.Println(syscall.Getpid(), mod23.Run())
}
