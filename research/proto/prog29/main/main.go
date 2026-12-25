package main

import (
	"fmt"
	"syscall"

	"myos/mod29"
)

func main() {
	fmt.Println(syscall.Getpid(), mod29.Run())
}
