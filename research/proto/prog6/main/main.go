package main

import (
	"fmt"
	"myos/host"
	"myos/mod6"
	"reflect"
)

func main() {
	host.Print(0)
	t := reflect.TypeOf(mod6.T{})
	fmt.Printf("direct type=%v name=%q pkg=%q str=%q\n", t, t.Name(), t.PkgPath(), t.String())
	mod6.UseType()
}
