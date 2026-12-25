package host

import (
	"fmt"
	"reflect"
)

func Show(x interface{ String() string }) {
	fmt.Printf("prog7 show type=%T name=%q pkg=%q value=%q\n", x, reflect.TypeOf(x).Name(), reflect.TypeOf(x).PkgPath(), x.String())
}
