package main

import (
	"myos/host"
	"myos/mod7"
)

func main() {
	host.Show(mod7.T{V: 1})
	mod7.UseInterface()
}
