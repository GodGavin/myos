package main

import (
	"myos/host"
	"myos/mod4"
)

func main() {
	host.Stop = 1
	mod4.Spin()
}
