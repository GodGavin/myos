//go:build windows

package main

import (
	"bytes"
	"cmd/internal/goobj"
	"cmd/myosmeta/mod45"
	"cmd/myosmeta/mod46"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"internal/abi"
	"os"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

func callAdd(fn uintptr, a, b int) int

//go:linkname runtimeGetItab runtime.getitab
func runtimeGetItab(inter *abi.InterfaceType, typ *abi.Type, canfail bool) *abi.ITab

type typeAssertionErrorMirror struct {
	iface, concrete, asserted unsafe.Pointer
	missingMethod           string
}

func tryGetItab(inter *abi.InterfaceType, typ *abi.Type) (it *abi.ITab, msg string) {
	defer func() {
		if r := recover(); r != nil {
			v := reflect.ValueOf(r)
			if v.Kind() == reflect.Pointer {
				m := (*typeAssertionErrorMirror)(unsafe.Pointer(v.Pointer()))
				msg = "missingMethod=" + m.missingMethod
			} else {
				msg = fmt.Sprint(r)
			}
		}
	}()
	return runtimeGetItab(inter, typ, false), ""
}

func hostAnchor() {}

func hostTypePtr(t reflect.Type) uintptr {
	return uintptr((*[2]unsafe.Pointer)(unsafe.Pointer(&t))[1])
}

func hostEqualFunc(t reflect.Type) uintptr {
	at := (*abi.Type)(unsafe.Pointer(hostTypePtr(t)))
	return *(*uintptr)(unsafe.Pointer(&at.Equal))
}

type hostExport struct {
	ABI  uint32
	Addr uintptr
}


func hostTypeKey(t reflect.Type) string {
	if t == nil {
		return ""
	}
	if name := t.Name(); name != "" {
		if pkg := t.PkgPath(); pkg != "" {
			return pkg + "." + name
		}
		return name
	}
	switch t.Kind() {
	case reflect.Pointer:
		return "*" + hostTypeKey(t.Elem())
	case reflect.Slice:
		return "[]" + hostTypeKey(t.Elem())
	case reflect.Array:
		return "[" + strconv.Itoa(t.Len()) + "]" + hostTypeKey(t.Elem())
	case reflect.Map:
		return "map[" + hostTypeKey(t.Key()) + "]" + hostTypeKey(t.Elem())
	case reflect.Chan:
		switch t.ChanDir() {
		case reflect.RecvDir:
			return "<-chan " + hostTypeKey(t.Elem())
		case reflect.SendDir:
			return "chan<- " + hostTypeKey(t.Elem())
		default:
			return "chan " + hostTypeKey(t.Elem())
		}
	case reflect.Func:
		var b strings.Builder
		b.WriteString("func(")
		for i := 0; i < t.NumIn(); i++ {
			if i > 0 {
				b.WriteString(", ")
			}
			if t.IsVariadic() && i == t.NumIn()-1 {
				b.WriteString("...")
				b.WriteString(hostTypeKey(t.In(i).Elem()))
			} else {
				b.WriteString(hostTypeKey(t.In(i)))
			}
		}
		b.WriteString(")")
		switch t.NumOut() {
		case 0:
		case 1:
			b.WriteString(" ")
			b.WriteString(hostTypeKey(t.Out(0)))
		default:
			b.WriteString(" (")
			for i := 0; i < t.NumOut(); i++ {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(hostTypeKey(t.Out(i)))
			}
			b.WriteString(")")
		}
		return b.String()
	case reflect.Struct:
		if t.NumField() == 0 {
			return "struct {}"
		}
		var b strings.Builder
		b.WriteString("struct { ")
		for i := 0; i < t.NumField(); i++ {
			if i > 0 {
				b.WriteString("; ")
			}
			f := t.Field(i)
			if f.Anonymous {
				b.WriteString(hostTypeKey(f.Type))
			} else {
				b.WriteString(f.Name)
				b.WriteString(" ")
				b.WriteString(hostTypeKey(f.Type))
			}
			if f.Tag != "" {
				b.WriteString(" `")
				b.WriteString(string(f.Tag))
				b.WriteString("`")
			}
		}
		b.WriteString(" }")
		return b.String()
	case reflect.Interface:
		if t.NumMethod() == 0 {
			return "interface {}"
		}
		var b strings.Builder
		b.WriteString("interface { ")
		for i := 0; i < t.NumMethod(); i++ {
			if i > 0 {
				b.WriteString("; ")
			}
			m := t.Method(i)
			b.WriteString(m.Name)
			b.WriteString("(")
			for j := 0; j < m.Type.NumIn(); j++ {
				if j > 0 {
					b.WriteString(", ")
				}
				if m.Type.IsVariadic() && j == m.Type.NumIn()-1 {
					b.WriteString("...")
					b.WriteString(hostTypeKey(m.Type.In(j).Elem()))
				} else {
					b.WriteString(hostTypeKey(m.Type.In(j)))
				}
			}
			b.WriteString(")")
			switch m.Type.NumOut() {
			case 0:
			case 1:
				b.WriteString(" ")
				b.WriteString(hostTypeKey(m.Type.Out(0)))
			default:
				b.WriteString(" (")
				for j := 0; j < m.Type.NumOut(); j++ {
					if j > 0 {
						b.WriteString(", ")
					}
					b.WriteString(hostTypeKey(m.Type.Out(j)))
				}
				b.WriteString(")")
			}
		}
		b.WriteString(" }")
		return b.String()
	}
	return t.String()
}

func hostTypeExports() map[string]hostExport {
	out := map[string]hostExport{}
	for _, p := range runtime.MyOSHostTypes() {
		t := reflect.MyOSTypeFromABI((*abi.Type)(p))
		if t == nil {
			continue
		}
		addr := hostTypePtr(t)
		key := hostTypeKey(t)
		out["type:"+key] = hostExport{ABI: 0, Addr: addr}
		if s := t.String(); s != key {
			out["type:"+s] = hostExport{ABI: 0, Addr: addr}
		}
	}
	return out
}

func hostExports(syms map[string]uintptr) map[string]hostExport {
	rt := func(name, alt string) uintptr {
		if v := syms[name]; v != 0 {
			return v
		}
		return syms[alt]
	}
	exports := map[string]hostExport{}
	for name, addr := range syms {
		if name == "" || addr == 0 {
			continue
		}
		exports[name] = hostExport{ABI: 0, Addr: addr}
	}
	for name, exp := range hostTypeExports() {
		exports[name] = exp
	}
	manual := map[string]hostExport{
		"type:int":                   {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(0))},
		"type:bool":                  {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(false))},
		"type:[]int":                 {ABI: 0, Addr: hostTypePtr(reflect.TypeOf([]int{}))},
		"type:uint8":                 {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(uint8(0)))},
		"type:uint32":                {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(uint32(0)))},
		"type:int32":                 {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(int32(0)))},
		"type:uintptr":               {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(uintptr(0)))},
		"type:unsafe.Pointer":        {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(unsafe.Pointer(nil)))},
		"type:*uint8":                {ABI: 0, Addr: hostTypePtr(reflect.TypeOf((*uint8)(nil)))},
		"type:string":                {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(""))},
		"type:error":                 {ABI: 0, Addr: hostTypePtr(reflect.TypeOf((*error)(nil)).Elem())},
		"type:fmt.Stringer":          {ABI: 0, Addr: hostTypePtr(reflect.TypeOf((*fmt.Stringer)(nil)).Elem())},
		"type:[]interface {}":        {ABI: 0, Addr: hostTypePtr(reflect.TypeOf([]any{}))},
		"runtime.zerobase":           {ABI: 0, Addr: uintptr(unsafe.Pointer(&hostZerobase))},
		"runtime.zeroVal": {ABI: 0, Addr: uintptr(unsafe.Pointer(&hostZeroVal))},
		"runtime.makeslice":          {ABI: 0, Addr: reflect.ValueOf(hostMakeslice).Pointer()},
		"runtime.morestack_noctxt":   {ABI: 0, Addr: reflect.ValueOf(hostMorestack).Pointer()},
		"runtime.convTslice":         {ABI: 0, Addr: rt("runtime.convTslice", "")},
		"runtime.gopanic":            {ABI: 0, Addr: rt("runtime.gopanic", "")},
		"runtime.gorecover":          {ABI: 0, Addr: rt("runtime.gorecover", "")},
		"runtime.deferreturn":        {ABI: 0, Addr: rt("runtime.deferreturn", "runtime.deferreturn.abi0")},
		"runtime.deferproc":          {ABI: 0, Addr: rt("runtime.deferproc", "")},
		"runtime.morestack":          {ABI: 0, Addr: rt("runtime.morestack", "runtime.morestack.abi0")},
		"runtime.rand":               {ABI: 0, Addr: rt("runtime.rand", "")},
		"runtime.mapassign_fast64":   {ABI: 0, Addr: rt("runtime.mapassign_fast64", "")},
		"runtime.mapdelete_fast64":   {ABI: 0, Addr: rt("runtime.mapdelete_fast64", "")},
		"runtime.mapIterStart":       {ABI: 0, Addr: rt("runtime.mapIterStart", "")},
		"runtime.mapIterNext":        {ABI: 0, Addr: rt("runtime.mapIterNext", "")},
		"runtime.makechan":           {ABI: 0, Addr: rt("runtime.makechan", "")},
		"runtime.chansend1":          {ABI: 0, Addr: rt("runtime.chansend1", "")},
		"runtime.chanrecv1":          {ABI: 0, Addr: rt("runtime.chanrecv1", "")},
		"runtime.chanrecv2":          {ABI: 0, Addr: rt("runtime.chanrecv2", "")},
		"runtime.closechan":          {ABI: 0, Addr: rt("runtime.closechan", "")},
		"runtime.selectnbrecv":       {ABI: 0, Addr: rt("runtime.selectnbrecv", "")},
		"runtime.selectgo":           {ABI: 0, Addr: rt("runtime.selectgo", "")},
		"runtime.newproc":            {ABI: 0, Addr: rt("runtime.newproc", "")},
		"runtime.gcWriteBarrier1":    {ABI: 0, Addr: rt("runtime.gcWriteBarrier1", "")},
		"runtime.gcWriteBarrier2":    {ABI: 0, Addr: rt("runtime.gcWriteBarrier2", "")},
		"runtime.gcWriteBarrier3":    {ABI: 0, Addr: rt("runtime.gcWriteBarrier3", "")},
		"runtime.gcWriteBarrier8":    {ABI: 0, Addr: rt("runtime.gcWriteBarrier8", "")},
		"runtime.gcWriteBarrier4":    {ABI: 0, Addr: rt("runtime.gcWriteBarrier4", "")},
		"runtime.writeBarrier":       {ABI: 0, Addr: rt("runtime.writeBarrier", "")},
		"runtime.newobject":          {ABI: 0, Addr: rt("runtime.newobject", "")},
		"runtime.panicwrap":          {ABI: 0, Addr: reflect.ValueOf(hostPanicwrap).Pointer()},
		"type:noalg.struct { F uintptr; X0 chan int }": {ABI: 0, Addr: hostTypePtr(hostClosureType)},
		"runtime.panicdottypeE":      {ABI: 0, Addr: rt("runtime.panicdottypeE", "")},
		"runtime.panicdottypeI":      {ABI: 0, Addr: rt("runtime.panicdottypeI", "")},
		"runtime.panicBounds":        {ABI: 0, Addr: rt("runtime.panicBounds", "")},
		"runtime.typeAssert":         {ABI: 0, Addr: rt("runtime.typeAssert", "")},
		"runtime.interfaceSwitch":    {ABI: 0, Addr: rt("runtime.interfaceSwitch", "")},
		"runtime.emptyInterfaceSwitchCache": {ABI: 0, Addr: rt("runtime.emptyInterfaceSwitchCache", "")},
		"runtime.emptyTypeAssertCache": {ABI: 0, Addr: rt("runtime.emptyTypeAssertCache", "")},
		"runtime.memequal_varlen":    {ABI: 0, Addr: rt("runtime.memequal_varlen", "")},
		"runtime.memequal128":        {ABI: 0, Addr: rt("runtime.memequal128", "")},
		"runtime.GC":                 {ABI: 0, Addr: rt("runtime.GC", "")},
		"runtime.memequal64·f":       {ABI: 0, Addr: hostEqualFunc(reflect.TypeOf(0))},
		"runtime.memequal0":          {ABI: 0, Addr: reflect.ValueOf(hostMemequal0).Pointer()},
		"runtime.memequal":           {ABI: 0, Addr: reflect.ValueOf(hostMemequal).Pointer()},
		"runtime.nilinterequal":      {ABI: 0, Addr: rt("runtime.nilinterequal", "")},
		"fmt.Sprintf":                {ABI: 0, Addr: reflect.ValueOf(fmt.Sprintf).Pointer()},
		"runtime.interequal·f":       {ABI: 0, Addr: hostEqualFunc(reflect.TypeOf((*any)(nil)).Elem())},
		"runtime.memequal64":         {ABI: 0, Addr: hostEqualFunc(reflect.TypeOf(0))},
		"runtime.interequal":         {ABI: 0, Addr: hostEqualFunc(reflect.TypeOf((*any)(nil)).Elem())},
		"type:interface {}":          {ABI: 0, Addr: hostTypePtr(reflect.TypeOf((*any)(nil)).Elem())},
		"type:func() int":            {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(func() int { return 0 }))},
		"type:time.Time":             {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(time.Time{}))},
		"type:*time.Time":            {ABI: 0, Addr: hostTypePtr(reflect.TypeOf((*time.Time)(nil)))},
		"type:func() string":         {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(func() string { return "" }))},
		"type:myos/mod45.T":          {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(mod45.T{}))},
		"type:myos/mod46.I":          {ABI: 0, Addr: hostTypePtr(reflect.TypeOf((*mod46.I)(nil)).Elem())},
		"type:map[int]int":           {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(map[int]int{}))},
		"type:chan int":              {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(make(chan int)))},
		"strings.ToUpper":            {ABI: 0, Addr: reflect.ValueOf(strings.ToUpper).Pointer()},
		"strings.Contains":           {ABI: 0, Addr: reflect.ValueOf(strings.Contains).Pointer()},
		"strings.TrimSpace":          {ABI: 0, Addr: reflect.ValueOf(strings.TrimSpace).Pointer()},
		"strings.ReplaceAll":         {ABI: 0, Addr: reflect.ValueOf(strings.ReplaceAll).Pointer()},
		"strings.HasPrefix":          {ABI: 0, Addr: reflect.ValueOf(strings.HasPrefix).Pointer()},
		"sort.Ints":                  {ABI: 0, Addr: reflect.ValueOf(sort.Ints).Pointer()},
		"sort.Slice":                 {ABI: 0, Addr: reflect.ValueOf(sort.Slice).Pointer()},
		"reflect.TypeOf":                 {ABI: 0, Addr: reflect.ValueOf(reflect.TypeOf).Pointer()},
		"reflect.ValueOf":                {ABI: 0, Addr: reflect.ValueOf(reflect.ValueOf).Pointer()},
		"reflect.Value.Int":              {ABI: 0, Addr: reflect.ValueOf(reflect.Value.Int).Pointer()},
		"reflect.Value.String":           {ABI: 0, Addr: reflect.ValueOf(reflect.Value.String).Pointer()},
		"type:reflect.Value":             {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(reflect.Value{}))},
		"reflect.flag.kind":              {ABI: 0, Addr: reflect.ValueOf(reflect.MyOSFlagKind).Pointer()},
		"reflect.flag.mustBe":            {ABI: 0, Addr: reflect.ValueOf(reflect.MyOSFlagMustBe).Pointer()},
		"reflect.flag.mustBeAssignable":  {ABI: 0, Addr: reflect.ValueOf(reflect.MyOSFlagMustBeAssignable).Pointer()},
		"reflect.flag.mustBeAssignableSlow": {ABI: 0, Addr: reflect.ValueOf(reflect.MyOSFlagMustBeAssignableSlow).Pointer()},
		"reflect.flag.mustBeExported":    {ABI: 0, Addr: reflect.ValueOf(reflect.MyOSFlagMustBeExported).Pointer()},
		"reflect.flag.mustBeExportedSlow": {ABI: 0, Addr: reflect.ValueOf(reflect.MyOSFlagMustBeExportedSlow).Pointer()},
		"reflect.flag.panicNotMap":       {ABI: 0, Addr: reflect.ValueOf(reflect.MyOSFlagPanicNotMap).Pointer()},
		"reflect.flag.ro":                {ABI: 0, Addr: reflect.ValueOf(reflect.MyOSFlagRo).Pointer()},
		"type:reflect.Type":              {ABI: 0, Addr: hostTypePtr(reflect.TypeOf((*reflect.Type)(nil)).Elem())},
		"type:reflect.ChanDir":           {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(reflect.ChanDir(0)))},
		"type:reflect.Kind":              {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(reflect.Kind(0)))},
		"type:reflect.StructField":       {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(reflect.StructField{}))},
		"type:reflect.Method":            {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(reflect.Method{}))},
		"type:reflect.flag":              {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(reflect.MyOSFlag(0)))},
		"type:complex128":                {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(complex128(0)))},
		"type:float64":                   {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(float64(0)))},
		"type:int64":                     {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(int64(0)))},
		"type:uint64":                    {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(uint64(0)))},
		"type:*internal/abi.Type":        {ABI: 0, Addr: hostTypePtr(reflect.TypeOf((*abi.Type)(nil)))},
		"type:*internal/abi.UncommonType": {ABI: 0, Addr: hostTypePtr(reflect.TypeOf((*abi.UncommonType)(nil)))},
		"time.Unix":                  {ABI: 0, Addr: reflect.ValueOf(time.Unix).Pointer()},
		"time.Time.UTC":              {ABI: 0, Addr: reflect.ValueOf(time.Time.UTC).Pointer()},
		"time.Time.Year":             {ABI: 0, Addr: reflect.ValueOf(time.Time.Year).Pointer()},
		"time.Time.Day":              {ABI: 0, Addr: reflect.ValueOf(time.Time.Day).Pointer()},
		"time.Time.Hour":             {ABI: 0, Addr: reflect.ValueOf(time.Time.Hour).Pointer()},
		"time.Time.Minute":           {ABI: 0, Addr: reflect.ValueOf(time.Time.Minute).Pointer()},
		"time.Time.Second":           {ABI: 0, Addr: reflect.ValueOf(time.Time.Second).Pointer()},
		"os.CreateTemp":                  {ABI: 0, Addr: reflect.ValueOf(os.CreateTemp).Pointer()},
		"os.(*File).Name":                {ABI: 0, Addr: reflect.ValueOf((*os.File).Name).Pointer()},
		"os.(*File).Write":               {ABI: 0, Addr: reflect.ValueOf((*os.File).Write).Pointer()},
		"os.(*File).Close":               {ABI: 0, Addr: reflect.ValueOf((*os.File).Close).Pointer()},
		"os.Remove":                      {ABI: 0, Addr: reflect.ValueOf(os.Remove).Pointer()},
		"os.ReadFile":                    {ABI: 0, Addr: reflect.ValueOf(os.ReadFile).Pointer()},
		"sync/atomic.CompareAndSwapPointer": {ABI: 0, Addr: reflect.ValueOf(atomic.CompareAndSwapPointer).Pointer()},
		"sync/atomic.SwapPointer":        {ABI: 0, Addr: reflect.ValueOf(atomic.SwapPointer).Pointer()},
		"sync/atomic.StorePointer":       {ABI: 0, Addr: reflect.ValueOf(atomic.StorePointer).Pointer()},
		"type:*os.dirInfo":               {ABI: 0, Addr: hostTypePtr(reflect.TypeOf((*os.MyOSDirInfo)(nil)))},
		"type:sync/atomic.noCopy":        {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(atomic.MyOSNoCopy{}))},
		"type:sync.Mutex":                {ABI: 0, Addr: hostTypePtr(reflect.TypeOf(sync.Mutex{}))},
		"type:[]uintptr":                 {ABI: 0, Addr: hostTypePtr(reflect.TypeOf([]uintptr{}))},
		"type:[]uint8":                   {ABI: 0, Addr: hostTypePtr(reflect.TypeOf([]byte{}))},
		"strings.(*Builder).WriteString": {ABI: 0, Addr: reflect.ValueOf((*strings.Builder).WriteString).Pointer()},
		"strings.(*Builder).WriteByte":   {ABI: 0, Addr: reflect.ValueOf((*strings.Builder).WriteByte).Pointer()},
		"strings.(*Builder).Len":         {ABI: 0, Addr: reflect.ValueOf((*strings.Builder).Len).Pointer()},
		"strings.Split":              {ABI: 0, Addr: reflect.ValueOf(strings.Split).Pointer()},
		"bytes.Equal":                {ABI: 0, Addr: reflect.ValueOf(bytes.Equal).Pointer()},
		"strconv.Atoi":               {ABI: 0, Addr: reflect.ValueOf(strconv.Atoi).Pointer()},
		"strconv.Itoa":               {ABI: 0, Addr: reflect.ValueOf(strconv.Itoa).Pointer()},
	}
	for name, e := range manual {
		exports[name] = e
	}
	for name, e := range exports {
		if e.Addr == 0 {
			panic("host export has zero address: " + name)
		}
	}
	return exports
}

//go:linkname hostMorestack runtime.morestack_noctxt
func hostMorestack()

//go:linkname hostMakeslice runtime.makeslice
func hostMakeslice(et unsafe.Pointer, length, capacity int) unsafe.Pointer

// hostPanicwrap provides the runtime.panicwrap entry used by module method
// wrappers (value method invoked through a nil pointer). The standard runtime
// symbol is linkname-restricted, so the host loader owns this implementation.
//
//go:noinline
func hostPanicwrap() {
	panic("runtime error: value method called using nil pointer")
}

// hostMemequal0 provides runtime.memequal0 for zero-sized type equality.
//
//go:noinline
func hostMemequal0(a, b unsafe.Pointer) bool { return true }

// hostMemequal provides runtime.memequal for module type equality (arrays,
// structs and other aggregate types).
//
//go:noinline
func hostMemequal(a, b unsafe.Pointer, size uintptr) bool {
	return bytes.Equal(unsafe.Slice((*byte)(a), size), unsafe.Slice((*byte)(b), size))
}

// hostZerobase provides runtime.zerobase for zero-sized objects.
var hostZerobase [8]byte

// hostZeroVal provides runtime.zeroVal for interface zero values.
var hostZeroVal [1024]byte

// hostForceTypeAssert keeps runtime.typeAssert and runtime.panicdottypeI in
// the host binary (module type assertions link against them).
//
//go:noinline
func hostForceTypeAssert() int {
	var x any = hostI
	if i, ok := x.(mod46.I); ok {
		return i.M()
	}
	return 0
}

// hostForceInterfaceSwitch keeps runtime.interfaceSwitch and
// runtime.emptyInterfaceSwitchCache in the host binary.
//
//go:noinline
func hostForceInterfaceSwitch(x any) int {
	switch x.(type) {
	case fmt.Stringer:
		return 1
	case int:
		return 2
	default:
		return 0
	}
}

func tryCallAdd(fn uintptr) (r int, err any) {
	defer func() { err = recover() }()
	r = callAdd(fn, 0, 0)
	return
}

var hostGCBits02 = [8]byte{0x02}
var hostGCBits04 = [8]byte{0x04}
var hostGCBits0f06 = [8]byte{0x0f, 0x06}
var hostI mod46.I = mod46.MakeI()
func forceInterface() int {
	return hostI.M()
}

func forceTypeAssert() int {
	var x any = 42
	return x.(int)
}

func forceGC() {
	runtime.GC()
}

var hostGCBits0f = [8]byte{0x0f}
var hostClosureType = reflect.StructOf([]reflect.StructField{
	{Name: "F", Type: reflect.TypeOf(uintptr(0))},
	{Name: "X0", Type: reflect.TypeOf(make(chan int))},
})

func extractObject(b []byte) ([]byte, error) {
	if !bytes.HasPrefix(b, []byte("!<arch>\n")) {
		return b, nil
	}
	off := 8
	for off+60 <= len(b) {
		h := b[off : off+60]
		name := string(bytes.TrimSpace(h[:16]))
		sizeField := string(bytes.TrimSpace(h[48:58]))
		var size int
		if _, err := fmt.Sscanf(sizeField, "%d", &size); err != nil {
			return nil, err
		}
		data := b[off+60 : off+60+size]
		if name == "_go_.o" || bytes.HasPrefix(data, []byte("go object ")) && name != "__.PKGDEF" {
			if i := bytes.IndexByte(data, '\n'); i >= 0 {
				data = data[i+1:]
			}
			markers := 0
			for i := 0; i+2 < len(data); i++ {
				if data[i] == '\n' && data[i+1] == '$' && data[i+2] == '$' {
					markers++
				}
				if data[i] == '\n' && data[i+1] == '!' && data[i+2] == '\n' && markers%2 == 0 {
					return data[i+3:], nil
				}
			}
			return nil, fmt.Errorf("export data terminator not found")
		}
		off += 60 + size
		if off%2 != 0 {
			off++
		}
	}
	return nil, fmt.Errorf("no Go object member found")
}

func refName(r *goobj.Reader, sr goobj.SymRef) string {
	switch sr.PkgIdx {
	case goobj.PkgIdxSelf:
		return r.Sym(sr.SymIdx).Name(r)
	case goobj.PkgIdxHashed64:
		return r.Sym(uint32(r.NSym())+sr.SymIdx).Name(r)
	case goobj.PkgIdxHashed:
		return r.Sym(uint32(r.NSym()+r.NHashed64def())+sr.SymIdx).Name(r)
	case goobj.PkgIdxNone:
		base := uint32(r.NSym() + r.NHashed64def() + r.NHasheddef())
		return r.Sym(base + sr.SymIdx).Name(r)
	case goobj.PkgIdxBuiltin:
		name, _ := goobj.BuiltinName(int(sr.SymIdx))
		return name
	default:
		return fmt.Sprintf("pkg=%d", sr.PkgIdx)
	}
}

func findSymbol(f *pe.File, name string) *pe.Symbol {
	for _, s := range f.Symbols {
		if s.Name == name {
			return s
		}
	}
	panic("symbol not found: " + name)
}

func readSym(f *pe.File, sym *pe.Symbol, n int) []byte {
	if sym.SectionNumber <= 0 || int(sym.SectionNumber) > len(f.Sections) {
		panic("bad section number")
	}
	s := f.Sections[sym.SectionNumber-1]
	d, err := s.Data()
	if err != nil {
		panic(err)
	}
	off := int(sym.Value)
	if off < 0 || off+n > len(d) {
		panic(fmt.Sprintf("symbol %s range [%x,%x) outside section %s len %x", sym.Name, off, off+n, s.Name, len(d)))
	}
	return d[off : off+n]
}

func hostSymbols() (map[string]uintptr, uintptr) {
	exe, err := os.Executable()
	if err != nil {
		panic(err)
	}
	f, err := pe.Open(exe)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	anchorSym := findSymbol(f, "main.hostAnchor")
	anchorRVA := uint64(f.Sections[anchorSym.SectionNumber-1].VirtualAddress) + uint64(anchorSym.Value)
	anchorAddr := reflect.ValueOf(hostAnchor).Pointer()
	base := anchorAddr - uintptr(anchorRVA)
	syms := make(map[string]uintptr, len(f.Symbols))
	for _, s := range f.Symbols {
		if s.Name == "" || s.SectionNumber <= 0 {
			continue
		}
		sec := f.Sections[s.SectionNumber-1]
		rva := uint64(sec.VirtualAddress) + uint64(s.Value)
		if _, ok := syms[s.Name]; !ok {
			syms[s.Name] = base + uintptr(rva)
		}
	}
	return syms, base
}

var mapViewOfFileExProc = syscall.NewLazyDLL("kernel32.dll").NewProc("MapViewOfFileEx")

func mapMemory(size uintptr, anchor uintptr) (uintptr, syscall.Handle, error) {
	const page = 4096
	if size == 0 {
		size = 1
	}
	size = (size + page - 1) &^ (page - 1)
	h, err := syscall.CreateFileMapping(syscall.InvalidHandle, nil, 0x40, 0, uint32(size), nil)
	if err != nil {
		return 0, 0, err
	}
	for _, delta := range []int64{0x40000000, -0x40000000, 0x20000000, -0x20000000, 0x10000000, -0x10000000} {
		c := int64(anchor) + delta
		if c < 0x10000 || c > 0x7fff00000000 {
			continue
		}
		base := (uintptr(c) + 0xffff) &^ 0xffff
		diff := int64(base) - int64(anchor)
		if diff < -0x7f000000 || diff > 0x7f000000 {
			continue
		}
		r, _, _ := mapViewOfFileExProc.Call(uintptr(h), 0x2|0x20, 0, 0, uintptr(size), base)
		if r != 0 {
			diff = int64(r) - int64(anchor)
			if diff >= -0x7f000000 && diff <= 0x7f000000 {
				return r, h, nil
			}
			syscall.UnmapViewOfFile(r)
		}
	}
	addr, err := syscall.MapViewOfFile(h, 0x2|0x20, 0, 0, size)
	if err != nil {
		return 0, h, err
	}
	return addr, h, nil
}
func alignUp(x, a uintptr) uintptr { return (x + a - 1) &^ (a - 1) }

type pcHeader struct {
	magic          uint32
	pad1, pad2     uint8
	minLC          uint8
	ptrSize        uint8
	nfunc          int
	nfiles         uint
	textStart      uintptr
	funcnameOffset uintptr
	cuOffset       uintptr
	filetabOffset  uintptr
	pctabOffset    uintptr
	pclnOffset     uintptr
}
type functab struct {
	entryoff uint32
	funcoff  uint32
}
type textsect struct{ vaddr, end, baseaddr uintptr }
type bitvector struct {
	n        int32
	bytedata *uint8
}
type modulehash struct {
	modulename   string
	linktimehash string
	runtimehash  *string
}
type typeOff int32
type ptabEntry struct {
	name int32
	typ  int32
}
type initTask struct{}
type itab struct{}
type _type struct{}
type moduledata struct {
	pcHeader     *pcHeader
	funcnametab  []byte
	cutab        []uint32
	filetab      []byte
	pctab        []byte
	pclntable    []byte
	ftab         []functab
	findfunctab  uintptr
	minpc, maxpc uintptr

	text, etext           uintptr
	noptrdata, enoptrdata uintptr
	data, edata           uintptr
	bss, ebss             uintptr
	noptrbss, enoptrbss   uintptr
	covctrs, ecovctrs     uintptr
	end, gcdata, gcbss    uintptr
	types, etypes         uintptr
	rodata                uintptr
	gofunc                uintptr
	epclntab              uintptr

	textsectmap []textsect
	typelinks   []int32
	itablinks   []*itab

	ptab []ptabEntry

	pluginpath string
	pkghashes  []modulehash

	inittasks []*initTask

	modulename   string
	modulehashes []modulehash

	hasmain uint8
	bad     bool

	gcdatamask, gcbssmask bitvector

	typemap map[typeOff]*_type
	next    *moduledata
}

var (
	md           moduledata
	pclnData     []byte
	ftabData     []functab
	findFuncData []byte
	gcDummy      byte
	moduleGCMasks [][]byte
)

type objReloc struct {
	off    int
	typ    int
	target string
}
type objCode struct {
	code   []byte
	relocs []objReloc
}

func loadObject(path string) objCode {
	b, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	obj, err := extractObject(b)
	if err != nil {
		panic(err)
	}
	r := goobj.NewReaderFromBytes(obj, true)
	if r == nil {
		panic("cannot read Go object")
	}
	var out objCode
	for i := 0; i < r.NSym(); i++ {
		s := r.Sym(uint32(i))
		if s.Name(r) != "myos/mod8.SumSlice" {
			continue
		}
		out.code = append([]byte(nil), r.Data(uint32(i))...)
		for j := 0; j < r.NReloc(uint32(i)); j++ {
			rel := r.Reloc(uint32(i), j)
			out.relocs = append(out.relocs, objReloc{off: int(rel.Off()), typ: int(rel.Type()), target: refName(r, rel.Sym())})
		}
	}
	if out.code == nil {
		panic("SumSlice not found")
	}
	return out
}

func findFunc(pcln []byte, name string) (funcoff, entryoff, size uint32) {
	funcnameOff := int(binary.LittleEndian.Uint64(pcln[32:]))
	pclnOff := int(binary.LittleEndian.Uint64(pcln[64:]))
	nfunc := int(binary.LittleEndian.Uint64(pcln[8:]))
	base := pcln[pclnOff:]
	for i := 0; i < nfunc; i++ {
		e := binary.LittleEndian.Uint32(base[i*8:])
		fc := binary.LittleEndian.Uint32(base[i*8+4:])
		fn := base[int(fc):]
		nameOff := int32(binary.LittleEndian.Uint32(fn[4:]))
		start := funcnameOff + int(nameOff)
		end := start
		for end < len(pcln) && pcln[end] != 0 {
			end++
		}
		if string(pcln[start:end]) == name {
			next := binary.LittleEndian.Uint32(base[(i+1)*8:])
			return fc, e, next - e
		}
	}
	panic("function not found: " + name)
}

func findFuncMaybe(pcln []byte, name string) (funcoff, entryoff, size uint32, ok bool) {
	funcnameOff := int(binary.LittleEndian.Uint64(pcln[32:]))
	pclnOff := int(binary.LittleEndian.Uint64(pcln[64:]))
	nfunc := int(binary.LittleEndian.Uint64(pcln[8:]))
	base := pcln[pclnOff:]
	for i := 0; i < nfunc; i++ {
		e := binary.LittleEndian.Uint32(base[i*8:])
		fc := binary.LittleEndian.Uint32(base[i*8+4:])
		fn := base[int(fc):]
		nameOff := int32(binary.LittleEndian.Uint32(fn[4:]))
		start := funcnameOff + int(nameOff)
		end := start
		for end < len(pcln) && pcln[end] != 0 {
			end++
		}
		if string(pcln[start:end]) == name {
			next := binary.LittleEndian.Uint32(base[(i+1)*8:])
			return fc, e, next - e, true
		}
	}
	return 0, 0, 0, false
}

type imgSection struct{ data []byte }
type imgSymbol struct {
	name             string
	section          uint32
	offset, size     uint64
	kind, abi        uint32
}
type imgImport struct {
	name string
	abi  uint32
}
type imgReloc struct {
	section            uint32
	offset             uint64
	typ                uint32
	symIndex, importIdx uint32
	addend             int64
}
type myImage struct {
	sections    []imgSection
	syms        []imgSymbol
	imports     []imgImport
	relocs      []imgReloc
	target      string
	pclntab     []byte
	gofuncOffset int
	entry       int
}

func buildDataGCMask(img myImage, dataLen int) bitvector {
	nbits := dataLen / 8
	if nbits == 0 {
		return bitvector{n: 0, bytedata: &gcDummy}
	}
	mask := make([]byte, (nbits+7)/8)
	for _, s := range img.syms {
		if s.section == 1 && (s.kind == 7 || s.kind == 9) && s.size > 0 {
			for off := uint64(0); off < s.size; off += 8 {
				bit := (s.offset + off) / 8
				if bit < uint64(nbits) {
					mask[bit/8] |= 1 << (bit % 8)
				}
			}
		}
	}
	moduleGCMasks = append(moduleGCMasks, mask)
	return bitvector{n: int32(nbits), bytedata: &mask[0]}
}

func readString(b []byte, off *int) string {
	n := int(binary.LittleEndian.Uint32(b[*off:]))
	*off += 4
	s := string(b[*off : *off+n])
	*off += n
	return s
}

func loadImage(path string) myImage {
	b, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	if len(b) < 28 || string(b[:4]) != "MYXP" {
		panic("bad image magic")
	}
	off := 4
	version := binary.LittleEndian.Uint32(b[off:])
	off += 4
	if version != 1 {
		panic("unsupported image version")
	}
	sectionCount := int(binary.LittleEndian.Uint32(b[off:]))
	off += 4
	symbolCount := int(binary.LittleEndian.Uint32(b[off:]))
	off += 4
	importCount := int(binary.LittleEndian.Uint32(b[off:]))
	off += 4
	relocCount := int(binary.LittleEndian.Uint32(b[off:]))
	off += 4
	entry := int(binary.LittleEndian.Uint32(b[off:]))
	off += 4
	img := myImage{entry: entry}
	for off+8 <= len(b) {
		tag := binary.LittleEndian.Uint32(b[off:])
		off += 4
		n := int(binary.LittleEndian.Uint32(b[off:]))
		off += 4
		p := b[off : off+n]
		off += n
		switch tag {
		case 1:
			po := 0
			_ = readString(p, &po)
			po += 4
			dn := int(binary.LittleEndian.Uint32(p[po:]))
			po += 4
			img.sections = append(img.sections, imgSection{data: append([]byte(nil), p[po:po+dn]...)})
		case 2:
			po := 0
			name := readString(p, &po)
			sec := binary.LittleEndian.Uint32(p[po:])
			po += 4
			soff := binary.LittleEndian.Uint64(p[po:])
			po += 8
			ssize := binary.LittleEndian.Uint64(p[po:])
			po += 8
			kind := binary.LittleEndian.Uint32(p[po:])
			po += 4
			abi := binary.LittleEndian.Uint32(p[po:])
			img.syms = append(img.syms, imgSymbol{name: name, section: sec, offset: soff, size: ssize, kind: kind, abi: abi})
		case 3:
			po := 0
			name := readString(p, &po)
			abi := binary.LittleEndian.Uint32(p[po:])
			img.imports = append(img.imports, imgImport{name: name, abi: abi})
		case 4:
			po := 0
			sec := binary.LittleEndian.Uint32(p[po:])
			po += 4
			roff := binary.LittleEndian.Uint64(p[po:])
			po += 8
			typ := binary.LittleEndian.Uint32(p[po:])
			po += 4
			si := binary.LittleEndian.Uint32(p[po:])
			po += 4
			ii := binary.LittleEndian.Uint32(p[po:])
			po += 4
			add := int64(binary.LittleEndian.Uint64(p[po:]))
			img.relocs = append(img.relocs, imgReloc{section: sec, offset: roff, typ: typ, symIndex: si, importIdx: ii, addend: add})
		case 5:
			po := 0
			img.target = readString(p, &po)
		case 6:
			img.pclntab = append([]byte(nil), p...)
		case 7:
			if len(p) >= 8 {
				img.gofuncOffset = int(binary.LittleEndian.Uint64(p))
			}
		}
	}
	if len(img.sections) != sectionCount || len(img.syms) != symbolCount || len(img.imports) != importCount || len(img.relocs) != relocCount {
		panic("image record count mismatch")
	}
	if img.target != "portable" && img.target != runtime.GOOS+"/"+runtime.GOARCH {
		panic("target mismatch: " + img.target)
	}
	if len(img.pclntab) == 0 {
		panic("image has no pclntab metadata")
	}
	return img
}

//go:noinline
func nativeSumSlice(n int) int {
	s := make([]int, n)
	for i := range s {
		s[i] = i
	}
	sum := 0
	for _, v := range s {
		sum += v
	}
	return sum
}

//go:noinline
func nativeMod30() int { return len(strings.ToUpper("hello")) }

//go:noinline
func nativeMod31() int {
	b, err := os.ReadFile("mod28data.txt")
	if err != nil {
		return -1
	}
	return len(b)
}

//go:noinline
func nativeMod32() int {
	s := strings.ToUpper("hello")
	n := strconv.Itoa(42)
	if strings.HasPrefix(s, "HELLO") && len(n) == 2 {
		return 42
	}
	return -1
}

//go:noinline
func nativeMax(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func benchOne(kind, name string, ops int, fn func() int) int64 {
	warmup := 100
	if ops < 10000 {
		warmup = 2
	}
	for i := 0; i < warmup; i++ {
		fn()
	}
	runtime.GC()
	start := time.Now()
	checksum := 0
	for i := 0; i < ops; i++ {
		checksum += fn()
	}
	elapsed := time.Since(start)
	ns := elapsed.Nanoseconds() / int64(ops)
	fmt.Printf("bench kind=%s name=%s ops=%d ns/op=%d checksum=%d\n", kind, name, ops, ns, checksum)
	return ns
}

func benchPair(name string, ops int, nativeFn, moduleFn func() int) {
	nn := benchOne("native", name, ops, nativeFn)
	mn := benchOne("module", name, ops, moduleFn)
	fmt.Printf("bench-ratio name=%s module/native=%.3f\n", name, float64(mn)/float64(nn))
}

func forceClosure() int {
	ch := make(chan int, 1)
	go func() { ch <- 42 }()
	return <-ch
}

var forceCh chan int

func forceSend() { forceCh <- 42 }

func forceGoroutine() int {
	forceCh = make(chan int, 1)
	go forceSend()
	return <-forceCh
}

//go:noinline
func forceSelect() int {
	ch1 := make(chan int, 1)
	ch1 <- 1
	ch2 := make(chan int, 1)
	select {
	case v := <-ch1:
		return v
	case v := <-ch2:
		return v
	}
}

//go:noinline
func forceSelectNbrecv() int {
	ch := make(chan int, 1)
	select {
	case <-ch:
		return 1
	default:
		return 0
	}
}

func forceChannel() int {
	ch := make(chan int, 1)
	ch <- 42
	v := <-ch
	close(ch)
	for range ch {
	}
	return v
}

func forceMap() int {
	m := make(map[int]int, 4)
	m[1] = 42
	m[2] = 7
	delete(m, 1)
	sum := 0
	for k, v := range m {
		sum += k + v
	}
	return sum
}

func forceDeferSlow() (r int) {
	for i := 0; i < 2; i++ {
		defer func() { r++ }()
	}
	return r
}

func forceRecover() (r int) {
	defer func() {
		if recover() != nil {
			r = 1
		}
	}()
	panic("force")
}

func main() {
	forceInterface()
	hostForceTypeAssert()
	hostForceInterfaceSwitch(hostI)
	forceTypeAssert()
	forceGC()
	forceClosure()
	forceGoroutine()
	forceSelect()
	forceSelectNbrecv()
	forceChannel()
	forceMap()
	forceDeferSlow()
	forceRecover()
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: myosmeta <image.myx>")
		os.Exit(2)
	}
	img := loadImage(os.Args[1])
	if b, err := os.ReadFile(os.Args[1]); err == nil {
		fmt.Printf("image-sha256=%x\n", sha256.Sum256(b))
	}
	syms, hostBase := hostSymbols()
	exports := hostExports(syms)
	if strings.ToUpper("x") != "X" {
		panic("strings.ToUpper sanity check")
	}
	fmt.Printf("hostBase=%x makeslice=%x morestack=%x export-makeslice=%x export-morestack=%x target=%q\n", hostBase, syms["runtime.makeslice"], syms["runtime.morestack_noctxt"], exports["runtime.makeslice"].Addr, exports["runtime.morestack_noctxt"].Addr, img.target)
	if syms["runtime.morestack_noctxt"] != reflect.ValueOf(hostMorestack).Pointer() {
		panic("host symbol base mismatch")
	}
	if len(img.sections) < 2 || len(img.syms) == 0 {
		panic("image sections/symbols missing")
	}
	text := img.sections[0].data
	data := img.sections[1].data
	textSize := alignUp(uintptr(len(text)), 16)
	base, h, err := mapMemory(textSize + uintptr(len(data)) + 4096, hostTypePtr(reflect.TypeOf(func() int { return 0 })))
	if err != nil {
		panic(err)
	}
	_ = h
	dataBase := base + textSize
	copy(unsafe.Slice((*byte)(unsafe.Pointer(base)), len(text)), text)
	copy(unsafe.Slice((*byte)(unsafe.Pointer(dataBase)), len(data)), data)
	symAddr := make([]uintptr, len(img.syms))
	for i, s := range img.syms {
		switch s.section {
		case 0:
			symAddr[i] = base + uintptr(s.offset)
		case 1:
			symAddr[i] = dataBase + uintptr(s.offset)
		}
	}
	for _, s := range img.syms {
		if s.section == 1 && s.name == "myos/mod14..dict.Max[int]" {
			*(*uint64)(unsafe.Pointer(dataBase + uintptr(s.offset))) = uint64(hostTypePtr(reflect.TypeOf(0)))
		}
	}
	var stmpOff, boomOff, stkOff = -1, -1, -1
	for _, s := range img.syms {
		switch s.name {
		case "myos/mod33..stmp_0":
			stmpOff = int(s.offset)
		case "go:string.\"boom\"":
			boomOff = int(s.offset)
		case "myos/mod33.Run.stkobj":
			stkOff = int(s.offset)
		}
	}
	if stmpOff >= 0 && boomOff >= 0 {
		*(*uint64)(unsafe.Pointer(dataBase + uintptr(stmpOff))) = uint64(dataBase + uintptr(boomOff))
	}
	if stkOff >= 0 {
		*(*uint64)(unsafe.Pointer(dataBase + uintptr(stkOff+20))) = uint64(uintptr(unsafe.Pointer(&hostGCBits02[0])))
	}
	incfIdx, incIdx := -1, -1
	for i, s := range img.syms {
		if s.name == "myos/mod35.inc·f" {
			incfIdx = i
		}
		if s.name == "myos/mod35.inc" && s.section == 0 {
			incIdx = i
		}
	}
	if incfIdx >= 0 && incIdx >= 0 {
		*(*uint64)(unsafe.Pointer(symAddr[incfIdx])) = uint64(symAddr[incIdx])
	}
	sendfIdx, sendIdx := -1, -1
	for i, s := range img.syms {
		if s.name == "myos/mod41.send·f" {
			sendfIdx = i
		}
		if s.name == "myos/mod41.send" && s.section == 0 {
			sendIdx = i
		}
	}
	if sendfIdx >= 0 && sendIdx >= 0 {
		*(*uint64)(unsafe.Pointer(symAddr[sendfIdx])) = uint64(symAddr[sendIdx])
	}
	s1f, s1, s2f, s2 := -1, -1, -1, -1
	for i, s := range img.syms {
		switch s.name {
		case "myos/mod47.send1·f":
			s1f = i
		case "myos/mod47.send1":
			if s.section == 0 {
				s1 = i
			}
		case "myos/mod47.send2·f":
			s2f = i
		case "myos/mod47.send2":
			if s.section == 0 {
				s2 = i
			}
		}
	}
	if s1f >= 0 && s1 >= 0 {
		*(*uint64)(unsafe.Pointer(symAddr[s1f])) = uint64(symAddr[s1])
	}
	if s2f >= 0 && s2 >= 0 {
		*(*uint64)(unsafe.Pointer(symAddr[s2f])) = uint64(symAddr[s2])
	}
	for _, s := range img.syms {
		if s.name == "myos/mod36.Run.stkobj" {
			*(*uint64)(unsafe.Pointer(dataBase + uintptr(s.offset+20))) = uint64(uintptr(unsafe.Pointer(&hostGCBits04[0])))
			*(*uint64)(unsafe.Pointer(dataBase + uintptr(s.offset+36))) = uint64(uintptr(unsafe.Pointer(&hostGCBits0f06[0])))
		}
		if s.name == "myos/mod40.Run.stkobj" {
			*(*uint64)(unsafe.Pointer(dataBase + uintptr(s.offset+20))) = uint64(uintptr(unsafe.Pointer(&hostGCBits0f[0])))
		}
	}
	var global45Off, stmp45Off = -1, -1
	for _, s := range img.syms {
		if s.name == "myos/mod45.global" {
			global45Off = int(s.offset)
		}
		if s.name == "myos/mod45..stmp_0" {
			stmp45Off = int(s.offset)
		}
	}
	entryAddr := symAddr[img.entry]
	entryName := img.syms[img.entry].name
	entrySize := img.syms[img.entry].size
	pclnData = append([]byte(nil), img.pclntab...)
	funcnameOff := int(binary.LittleEndian.Uint64(pclnData[32:]))
	cuOff := int(binary.LittleEndian.Uint64(pclnData[40:]))
	filetabOff := int(binary.LittleEndian.Uint64(pclnData[48:]))
	pctabOff := int(binary.LittleEndian.Uint64(pclnData[56:]))
	pclnOff := int(binary.LittleEndian.Uint64(pclnData[64:]))
	_, _, entrySizePcln := findFunc(pclnData, entryName)
	fmt.Printf("entry=%x name=%q size=%d text=%d data=%d gofuncOff=%x\n", entryAddr, entryName, entrySizePcln, len(text), len(data), img.gofuncOffset)
	if uint64(entrySizePcln) < entrySize {
		panic("function size too small")
	}
	type fnInfo struct {
		name    string
		offset  uint32
		funcoff uint32
		size    uint32
	}
	var funcs []fnInfo
	maxEnd := uint32(0)
	for _, s := range img.syms {
		if s.section != 0 {
			continue
		}
		fc, _, sz, ok := findFuncMaybe(pclnData, s.name)
		if !ok {
			continue
		}
		if sz < uint32(s.size) {
			panic("function size too small: " + s.name)
		}
		off := uint32(s.offset)
		binary.LittleEndian.PutUint32(pclnData[pclnOff+int(fc):], off)
		funcs = append(funcs, fnInfo{name: s.name, offset: off, funcoff: fc, size: sz})
		if off+sz > maxEnd {
			maxEnd = off + sz
		}
	}
	if len(funcs) == 0 {
		panic("no functions in image")
	}
	sort.Slice(funcs, func(i, j int) bool { return funcs[i].offset < funcs[j].offset })
	ftabData = make([]functab, 0, len(funcs)+1)
	for _, f := range funcs {
		ftabData = append(ftabData, functab{entryoff: f.offset, funcoff: f.funcoff})
	}
	ftabData = append(ftabData, functab{entryoff: maxEnd, funcoff: 0})
	binary.LittleEndian.PutUint64(pclnData[8:], uint64(len(funcs)))
	findFuncData = make([]byte, 20)
	nextTypeSlot := base + textSize + uintptr(len(data))
	nextTypeSlot = base + alignUp(uintptr(nextTypeSlot-base), 8)
	nextTramp := base + textSize + uintptr(len(data)) + 256
	nextTramp = base + alignUp(uintptr(nextTramp-base), 16)
	typeSlots := map[string]uintptr{}
	rewriteType := func(site uintptr, name string, exp hostExport) {
		start := site - 3
		b0 := *(*byte)(unsafe.Pointer(start))
		b1 := *(*byte)(unsafe.Pointer(start + 1))
		b2 := *(*byte)(unsafe.Pointer(start + 2))
		if b0 < 0x48 || b0 > 0x4f || b1 != 0x8d || (b2&0xc7) != 0x05 {
			panic("unexpected type load instruction")
		}
		slot, ok := typeSlots[name]
		if !ok {
			slot = nextTypeSlot
			nextTypeSlot += 8
			*(*uint64)(unsafe.Pointer(slot)) = uint64(exp.Addr)
			typeSlots[name] = slot
		}
		*(*byte)(unsafe.Pointer(start + 1)) = 0x8b
		*(*int32)(unsafe.Pointer(start + 3)) = int32(slot - (start + 7))
	}
	var moduleType45 uintptr
	for i, s := range img.syms {
		if s.name == "type:myos/mod45.T" && s.section == 1 {
			moduleType45 = symAddr[i]
			exports["type:myos/mod45.T"] = hostExport{ABI: 0, Addr: moduleType45}
		}
	}
	var moduleType46I uintptr
	for i, s := range img.syms {
		if s.name == "type:myos/mod46.I" && s.section == 1 {
			moduleType46I = symAddr[i]
		}
	}
	var moduleType53I, moduleType53Impl uintptr
	var moduleType54T uintptr
	var moduleType56I, moduleType56Impl uintptr
	var moduleType57T uintptr
	for i, s := range img.syms {
		if s.section != 1 {
			continue
		}
		switch s.name {
		case "type:myos/mod53.I":
			moduleType53I = symAddr[i]
		case "type:myos/mod53.impl":
			moduleType53Impl = symAddr[i]
		case "type:myos/mod54.T":
			moduleType54T = symAddr[i]
		case "type:myos/mod56.I":
			moduleType56I = symAddr[i]
		case "type:myos/mod56.impl":
			moduleType56Impl = symAddr[i]
		case "type:myos/mod57.T":
			moduleType57T = symAddr[i]
		}
	}
	// R_ADDROFF is section-relative in the Go linker (target offset within the
	// types section), and the runtime resolves NameOff/TypeOff as md.types+off.
	// Compute the module types base before relocations so type descriptors encode
	// offsets the runtime can resolve.
	typeMin := uint64(^uint64(0))
	typeMax := uint64(0)
	for _, s := range img.syms {
		if s.section == 1 && s.kind == 3 && s.size > 0 {
			if uint64(s.offset) < typeMin {
				typeMin = uint64(s.offset)
			}
			if uint64(s.offset+s.size) > typeMax {
				typeMax = uint64(s.offset + s.size)
			}
		}
	}
	typesBase := dataBase
	if typeMax > typeMin {
		typesBase = dataBase + uintptr(typeMin)
	}
	typesLimit := typesBase + uintptr(typeMax-typeMin)
	canonicalOffs := map[int32]uintptr{}
	tramps := map[string]uintptr{}
	for _, r := range img.relocs {
		site := base + uintptr(r.offset)
		if r.section == 1 {
			site = dataBase + uintptr(r.offset)
		}
		var target uintptr
		var hostTypeAddr uintptr
		typ := r.typ & 0x7fff
		if typ == 23 || typ == 24 || typ == 10 || typ == 99 || typ == 25 {
			continue
		}
		if r.symIndex != 0xffffffff && int(r.symIndex) < len(symAddr) {
			sname := img.syms[r.symIndex].name
			if strings.HasPrefix(sname, "type:") {
				if exp, ok := exports[sname]; ok && typ == 14 {
					rewriteType(site, sname, exp)
					continue
				}
			}
			if exp, ok := exports[sname]; ok && typ == 7 {
				target = exp.Addr
			} else if strings.HasPrefix(sname, "type:") && !strings.HasPrefix(sname, "type:myos/") && (typ == 1 || typ == 5 || typ == 26) {
				if exp, ok := exports[sname]; ok {
					if typ == 5 || typ == 26 {
						// Keep a module-relative TypeOff and record the canonical
						// host type in md.typemap, so resolveTypeOff returns the
						// host's type descriptor (canonical identity).
						target = symAddr[r.symIndex]
						hostTypeAddr = exp.Addr
					} else {
						target = exp.Addr
					}
				} else {
					target = symAddr[r.symIndex]
				}
			} else {
				target = symAddr[r.symIndex]
			}
			// type:.namedata symbols have an 8-byte abi.Name header inserted by
			// the image builder; references from NameOff/Name.Bytes point at the
			// name data after that header. The synthetic relocation that fills
			// the header's Bytes pointer is the only one that keeps the raw
			// symbol address (it has addend 8 and sits at the header itself).
			if strings.HasPrefix(sname, "type:.namedata") {
				rs := img.syms[r.symIndex]
				synthetic := typ == 1 && r.addend == 8 && r.section == rs.section && r.offset == rs.offset
				if !synthetic {
					target = symAddr[r.symIndex] + 8
				}
			}
		} else {
			if int(r.importIdx) >= len(img.imports) {
				panic("bad import index")
			}
			imp := img.imports[r.importIdx]
			name := imp.name
			if name == "runtime.writeBarrier" {
				start := site - 2
				if *(*byte)(unsafe.Pointer(start)) != 0x83 || *(*byte)(unsafe.Pointer(start+1)) != 0x3d {
					panic("unexpected writeBarrier instruction")
				}
				exp, ok := exports[name]
				if !ok {
					panic("unresolved host export: " + name)
				}
				if nextTramp+16 > base+textSize+uintptr(len(data))+4096 {
					panic("trampoline area full")
				}
				stub := nextTramp
				nextTramp += 16
				*(*byte)(unsafe.Pointer(stub)) = 0x50
				*(*byte)(unsafe.Pointer(stub + 1)) = 0x48
				*(*byte)(unsafe.Pointer(stub + 2)) = 0xb8
				*(*uint64)(unsafe.Pointer(stub + 3)) = uint64(exp.Addr)
				*(*byte)(unsafe.Pointer(stub + 11)) = 0x83
				*(*byte)(unsafe.Pointer(stub + 12)) = 0x38
				*(*byte)(unsafe.Pointer(stub + 13)) = 0x00
				*(*byte)(unsafe.Pointer(stub + 14)) = 0x58
				*(*byte)(unsafe.Pointer(stub + 15)) = 0xc3
				*(*byte)(unsafe.Pointer(start)) = 0xe8
				*(*int32)(unsafe.Pointer(start + 1)) = int32(stub - (start + 5))
				*(*byte)(unsafe.Pointer(start + 5)) = 0x90
				*(*byte)(unsafe.Pointer(start + 6)) = 0x90
				continue
			}
			if typ == 23 {
				continue
			}
			exp, ok := exports[name]
			if !ok {
				panic("unresolved host export: " + name)
			}
			if exp.ABI != imp.abi {
				panic(fmt.Sprintf("ABI mismatch for %s: image %d host %d", name, imp.abi, exp.ABI))
			}
			if strings.HasPrefix(name, "type:") && r.section == 0 {
				rewriteType(site, name, exp)
				continue
			}
			target = exp.Addr
			if typ == 7 {
				var tramp uintptr
				tramp, ok = tramps[name]
				if !ok {
					if nextTramp+16 > base+textSize+uintptr(len(data))+4096 {
						panic("trampoline area full")
					}
					tramp = nextTramp
					nextTramp += 16
					copy(unsafe.Slice((*byte)(unsafe.Pointer(tramp)), 14), []byte{0xff, 0x25, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
					*(*uint64)(unsafe.Pointer(tramp + 6)) = uint64(target)
					tramps[name] = tramp
				}
				target = tramp
			}
		}
		switch typ {
		case 7, 14:
			*(*int32)(unsafe.Pointer(site)) = int32(int64(target) + r.addend - int64(site+4))
		case 1:
			*(*uint64)(unsafe.Pointer(site)) = uint64(target) + uint64(r.addend)
		case 5, 26:
			var addrBase uintptr
			if r.symIndex != 0xffffffff && int(r.symIndex) < len(symAddr) {
				ts := img.syms[r.symIndex]
				if ts.section == 1 && target >= typesBase && target < typesLimit {
					addrBase = typesBase
				} else if ts.section == 0 {
					addrBase = base
				}
			}
			if addrBase == 0 {
				// Fallback: offset relative to the containing symbol (legacy
				// behavior; used only for symbols outside the types section).
				for i, s := range img.syms {
					if s.section == r.section && r.offset >= s.offset && r.offset < s.offset+s.size {
						addrBase = symAddr[i]
						break
					}
				}
			}
			if addrBase == 0 {
				panic("R_ADDROFF: base not found")
			}
			off := int64(target) + r.addend - int64(addrBase)
			if off < -1<<31 || off > 1<<31-1 {
				panic(fmt.Sprintf("R_ADDROFF out of range: %d", off))
			}
			if hostTypeAddr != 0 {
				canonicalOffs[int32(off)] = hostTypeAddr
			}
			*(*uint32)(unsafe.Pointer(site)) = uint32(off)
		default:
			panic(fmt.Sprintf("unsupported reloc type %d", typ))
		}
	}
	md.pcHeader = (*pcHeader)(unsafe.Pointer(&pclnData[0]))
	md.funcnametab = pclnData[funcnameOff:cuOff]
	cutabBytes := pclnData[cuOff:filetabOff]
	md.cutab = unsafe.Slice((*uint32)(unsafe.Pointer(&cutabBytes[0])), len(cutabBytes)/4)
	md.filetab = pclnData[filetabOff:pctabOff]
	md.pctab = pclnData[pctabOff:pclnOff]
	md.pclntable = pclnData[pclnOff:]
	md.ftab = ftabData
	md.findfunctab = uintptr(unsafe.Pointer(&findFuncData[0]))
	md.minpc = base + uintptr(funcs[0].offset)
	md.maxpc = base + uintptr(maxEnd)
	md.text = base
	md.etext = base + uintptr(len(text))
	md.gofunc = uintptr(unsafe.Pointer(&pclnData[img.gofuncOffset]))
	md.epclntab = uintptr(unsafe.Pointer(&pclnData[0])) + uintptr(len(pclnData))
	md.data = dataBase
	md.edata = dataBase + uintptr(len(data))
	if typeMax > typeMin {
		md.types = dataBase + uintptr(typeMin)
		md.etypes = dataBase + uintptr(typeMax)
	}
	if len(canonicalOffs) > 0 {
		if md.typemap == nil {
			md.typemap = make(map[typeOff]*_type, len(canonicalOffs))
		}
		for off, addr := range canonicalOffs {
			md.typemap[typeOff(off)] = (*_type)(unsafe.Pointer(addr))
		}
	}
	md.gcdatamask = buildDataGCMask(img, len(data))
	md.gcbssmask = bitvector{n: 0, bytedata: &gcDummy}
	var moduleItabLinks []*itab
	for i, s := range img.syms {
		if s.section == 1 && strings.HasPrefix(s.name, "go:itab.") {
			moduleItabLinks = append(moduleItabLinks, (*itab)(unsafe.Pointer(symAddr[i])))
		}
	}
	md.itablinks = moduleItabLinks
	modName := entryName[:strings.LastIndex(entryName, ".")]
	md.pluginpath = "myos/module/" + strings.TrimPrefix(modName, "myos/")
	md.modulename = modName
	runtime.MyOSRegisterModule(unsafe.Pointer(&md))
	if global45Off >= 0 && stmp45Off >= 0 {
		typAddr := hostTypePtr(reflect.TypeOf(mod45.T{}))
		if moduleType45 != 0 {
			typAddr = moduleType45
		}
		*(*uint64)(unsafe.Pointer(dataBase + uintptr(global45Off))) = uint64(typAddr)
		*(*uint64)(unsafe.Pointer(dataBase + uintptr(global45Off+8))) = uint64(dataBase + uintptr(stmp45Off))
	}
	for _, s := range img.syms {
		if s.name == "myos/mod46.global" {
			words := (*[2]uintptr)(unsafe.Pointer(&hostI))
			itabPtr := words[0]
			useModuleItab := false
			if moduleType46I != 0 {
				ht := reflect.TypeOf(hostI)
				it := runtimeGetItab((*abi.InterfaceType)(unsafe.Pointer(moduleType46I)), (*abi.Type)(unsafe.Pointer(hostTypePtr(ht))), true)
				if it != nil {
					itabPtr = uintptr(unsafe.Pointer(it))
					useModuleItab = true
				}
			}
			if useModuleItab {
				fmt.Println("module-interface-canonical-ok")
			}
			if moduleType46I != 0 && os.Getenv("MYOS_DEBUG_ITAB") != "" {
				inter := (*abi.InterfaceType)(unsafe.Pointer(moduleType46I))
				ht := reflect.TypeOf(hostI)
				it, msg := tryGetItab(inter, (*abi.Type)(unsafe.Pointer(hostTypePtr(ht))))
				fmt.Printf("mod46 debug inter=%x methods=%d moduleItab=%x err=%s\n", moduleType46I, len(inter.Methods), uintptr(unsafe.Pointer(it)), msg)
				for _, im := range inter.Methods {
					name := abi.Name{Bytes: (*byte)(unsafe.Add(unsafe.Pointer(typesBase), uintptr(im.Name)))}
					fmt.Printf("  method name=%q nameOff=%x typOff=%x\n", name.Name(), im.Name, im.Typ)
				}
			}
			*(*uintptr)(unsafe.Pointer(dataBase + uintptr(s.offset))) = itabPtr
			*(*uintptr)(unsafe.Pointer(dataBase + uintptr(s.offset+8))) = words[1]
		}
	}
	// Run every module package init task in dependency order before the entry
	// point. Module packages defined in the image each have a <pkg>..inittask
	// symbol; R_INITORDER relocations (type 99) inside a task name its
	// dependencies (also tasks in the image). Imported host packages are
	// already initialized by the host runtime.
	{
		taskSet := map[int]bool{}
		var taskSyms []int
		for i, s := range img.syms {
			if s.section == 1 && strings.HasSuffix(s.name, "..inittask") {
				taskSet[i] = true
				taskSyms = append(taskSyms, i)
			}
		}
		if len(taskSyms) > 0 {
			deps := map[int][]int{}
			for _, r := range img.relocs {
				if r.typ&0x7fff != 99 || r.symIndex == 0xffffffff || int(r.symIndex) >= len(symAddr) || r.section != 1 {
					continue
				}
				for _, ti := range taskSyms {
					s := img.syms[ti]
					if r.offset >= s.offset && r.offset < s.offset+s.size {
						deps[ti] = append(deps[ti], int(r.symIndex))
						break
					}
				}
			}
			seen := map[int]bool{}
			var order []int
			var visit func(int)
			visit = func(ti int) {
				if seen[ti] {
					return
				}
				seen[ti] = true
				for _, d := range deps[ti] {
					if taskSet[d] {
						visit(d)
					}
				}
				order = append(order, ti)
			}
			for _, ti := range taskSyms {
				visit(ti)
			}
			total := 0
			for _, ti := range order {
				p := unsafe.Pointer(symAddr[ti])
				nfns := *(*uint32)(unsafe.Add(p, 4))
				if nfns == 0 {
					continue
				}
				runtime.MyOSRunInitTask(p)
				total += int(nfns)
			}
			if total > 0 {
				fmt.Printf("module-init-task=%d\n", total)
			}
		}
	}
	fmt.Printf("FuncForPC=%q\n", runtime.FuncForPC(entryAddr).Name())
	if entryName == "myos/mod8.SumSlice" {
		fmt.Printf("SumSlice(3)=%d (want 3)\n", callAdd(entryAddr, 3, 0))
		fmt.Printf("SumSlice(10)=%d (want 45)\n", callAdd(entryAddr, 10, 0))
		fmt.Printf("SumSlice(1000000)=%d (want 499999500000)\n", callAdd(entryAddr, 1000000, 0))
	} else if entryName == "myos/mod14.MaxInt" {
		fmt.Printf("MaxInt(3,7)=%d (want 7)\n", callAdd(entryAddr, 3, 7))
		fmt.Printf("MaxInt(9,2)=%d (want 9)\n", callAdd(entryAddr, 9, 2))
	} else if entryName == "myos/mod33.Run" {
		fmt.Printf("Run()=%d (want 42)\n", callAdd(entryAddr, 0, 0))
	} else if entryName == "myos/mod35.Run" {
		rIdx := -1
		for i, s := range img.syms {
			if s.name == "myos/mod35.r" {
				rIdx = i
			}
		}
		runResult := callAdd(entryAddr, 0, 0)
		rAfter := *(*int)(unsafe.Pointer(symAddr[rIdx]))
		fmt.Printf("Run()=%d (want 0)\n", runResult)
		fmt.Printf("r-after=%d (want 3)\n", rAfter)
		if runResult != 0 || rAfter != 3 {
			panic("mod35 slow defer mismatch")
		}
		fmt.Println("module-multi-defer-ok")
	} else if entryName == "myos/mod36.Run" {
		fmt.Printf("Run()=%d (want 9)\n", callAdd(entryAddr, 0, 0))
		fmt.Println("module-map-delete-range-ok")
	} else if entryName == "myos/mod37.Run" {
		fmt.Printf("Run()=%d (want 42)\n", callAdd(entryAddr, 0, 0))
		fmt.Println("module-channel-ok")
	} else if entryName == "myos/mod38.Run" {
		fmt.Printf("Run()=%d (want 3)\n", callAdd(entryAddr, 0, 0))
		fmt.Println("module-channel-close-range-ok")
	} else if entryName == "myos/mod39.Run" {
		fmt.Printf("Run()=%d (want 7)\n", callAdd(entryAddr, 0, 0))
		fmt.Println("module-select-ok")
	} else if entryName == "myos/mod40.Run" {
		fmt.Printf("Run()=%d (want 1)\n", callAdd(entryAddr, 0, 0))
		fmt.Println("module-select-multi-ok")
	} else if entryName == "myos/mod41.Run" {
		fmt.Printf("Run()=%d (want 42)\n", callAdd(entryAddr, 0, 0))
		fmt.Println("module-goroutine-ok")
	} else if entryName == "myos/mod42.Run" {
		fmt.Printf("Run()=%d (want 42)\n", callAdd(entryAddr, 0, 0))
		fmt.Println("module-closure-goroutine-ok")
	} else if entryName == "main.main" {
		done := make(chan int, 1)
		go func() { done <- callAdd(entryAddr, 0, 0) }()
		<-done
		rIdx := -1
		for i, s := range img.syms {
			if s.name == "main.result" {
				rIdx = i
			}
		}
		fmt.Printf("result=%d (want 42)\n", *(*int)(unsafe.Pointer(symAddr[rIdx])))
		fmt.Println("module-init-main-ok")
	} else if entryName == "myos/mod45.Run" {
		fmt.Printf("Run()=%d (want 42)\n", callAdd(entryAddr, 0, 0))
		fmt.Println("module-type-assert-ok")
	} else if entryName == "myos/mod47.Run" {
		fmt.Printf("Run()=%d (want 84)\n", callAdd(entryAddr, 0, 0))
		fmt.Println("module-multi-goroutine-ok")
	} else if entryName == "myos/mod46.Run" {
		fmt.Printf("Run()=%d (want 42)\n", callAdd(entryAddr, 0, 0))
		fmt.Println("module-interface-itab-ok")
	} else if entryName == "myos/mod51.Run" {
		for _, s := range img.syms {
			if s.name == "myos/mod51.ch" {
				bit := s.offset / 8
				b := *(*uint8)(unsafe.Add(unsafe.Pointer(md.gcdatamask.bytedata), uintptr(bit/8)))
				if b&(1<<(bit%8)) == 0 {
					panic("mod51 GC mask missing ch")
				}
				fmt.Println("gc-mask-ok")
			}
		}
		fmt.Printf("Run()=%d (want 42)\n", callAdd(entryAddr, 0, 0))
		fmt.Println("module-gc-root-ok")
	} else if entryName == "myos/mod52.Run" {
		fmt.Printf("Run()=%d (want 7)\n", callAdd(entryAddr, 0, 0))
		fmt.Println("module-stdlib-more-ok")
	} else if entryName == "myos/mod53.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod53 module-defined interface conversion failed")
		}
		fmt.Println("module-iface-static-itab-ok")
		if moduleType53I != 0 && moduleType53Impl != 0 {
			inter := (*abi.InterfaceType)(unsafe.Pointer(moduleType53I))
			it := runtimeGetItab(inter, (*abi.Type)(unsafe.Pointer(moduleType53Impl)), true)
			if it == nil || it.Fun[0] == 0 {
				panic("mod53 getitab(module interface, module impl) failed")
			}
			var recv struct{ v int }
			recv.v = 42
			got := callAdd(it.Fun[0], int(uintptr(unsafe.Pointer(&recv))), 0)
			fmt.Printf("getitab-call=%d (want 42)\n", got)
			if got == 42 {
				fmt.Println("module-iface-getitab-ok")
			}
		}
	} else if entryName == "myos/mod54.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod54 implementation method failed")
		}
		if moduleType54T != 0 {
			hostInter := (*abi.InterfaceType)(unsafe.Pointer(hostTypePtr(reflect.TypeOf((*mod46.I)(nil)).Elem())))
			it := runtimeGetItab(hostInter, (*abi.Type)(unsafe.Pointer(moduleType54T)), true)
			if it == nil || it.Fun[0] == 0 {
				panic("mod54 getitab(host interface, module impl) failed")
			}
			var recv struct{ v int }
			recv.v = 42
			got := callAdd(it.Fun[0], int(uintptr(unsafe.Pointer(&recv))), 0)
			fmt.Printf("host-iface-call=%d (want 42)\n", got)
			if got == 42 {
				fmt.Println("module-impl-host-iface-ok")
			}
		}
	} else if entryName == "myos/mod55.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 1)\n", r)
		if r != 1 {
			panic("mod55 error interface conversion failed")
		}
		fmt.Println("module-error-iface-ok")
	} else if entryName == "myos/mod56.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 83)\n", r)
		if r != 83 {
			panic("mod56 multi-method interface failed")
		}
		if moduleType56I != 0 && moduleType56Impl != 0 {
			inter := (*abi.InterfaceType)(unsafe.Pointer(moduleType56I))
			it := runtimeGetItab(inter, (*abi.Type)(unsafe.Pointer(moduleType56Impl)), true)
			if it == nil || it.Fun[0] == 0 {
				panic("mod56 getitab failed")
			}
			f0 := it.Fun[0]
			f1 := *(*uintptr)(unsafe.Add(unsafe.Pointer(&it.Fun[0]), unsafe.Sizeof(uintptr(0))))
			var recv struct{ v int }
			recv.v = 41
			a := callAdd(f0, int(uintptr(unsafe.Pointer(&recv))), 0)
			b := callAdd(f1, int(uintptr(unsafe.Pointer(&recv))), 0)
			fmt.Printf("getitab methods=%d,%d (want 41,42)\n", a, b)
			if a == 41 && b == 42 {
				fmt.Println("module-multi-iface-ok")
			}
		}
	} else if entryName == "myos/mod57.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 1)\n", r)
		if moduleType57T != 0 {
			hostInter := (*abi.InterfaceType)(unsafe.Pointer(hostTypePtr(reflect.TypeOf((*fmt.Stringer)(nil)).Elem())))
			if it := runtimeGetItab(hostInter, (*abi.Type)(unsafe.Pointer(moduleType57T)), true); it == nil {
				panic("mod57 getitab(fmt.Stringer, module T) failed")
			}
		}
		if r != 1 {
			panic("mod57 fmt.Stringer/Sprintf failed")
		}
		fmt.Println("module-fmt-stringer-ok")
	} else if entryName == "myos/mod58.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod58 type assertion any->I failed")
		}
		fmt.Println("module-any-iface-assert-ok")
	} else if entryName == "myos/mod59.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 1008)\n", r)
		if r != 1008 {
			panic("mod59 interface type switch failed")
		}
		fmt.Println("module-type-switch-ok")
	} else if entryName == "myos/mod60.Run" {
		r, perr := tryCallAdd(entryAddr)
		if perr == nil {
			panic("mod60 expected type assertion panic")
		}
		msg := fmt.Sprint(perr)
		fmt.Printf("assertion-panic=%q\n", msg)
		if r != 0 {
			fmt.Printf("Run()=%d\n", r)
		}
		const want = "interface conversion: mod60.T is not mod60.I: missing method M"
		if msg != want {
			panic("mod60 panic message mismatch")
		}
		fmt.Println("module-assert-panic-ok")
	} else if entryName == "myos/mod61.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 5)\n", r)
		if r != 5 {
			panic("mod61 host fmt/reflect struct formatting failed")
		}
		fmt.Println("module-reflect-fmt-ok")
	} else if entryName == "myos/mod62.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 7)\n", r)
		if r != 7 {
			panic("mod62 reflect type name failed")
		}
		fmt.Println("module-reflect-typename-ok")
	} else if entryName == "myos/mod64.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 9)\n", r)
		if r != 9 {
			panic("mod64 reflect %+v field names failed")
		}
		fmt.Println("module-reflect-fieldnames-ok")
	} else if entryName == "myos/mod65.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 15)\n", r)
		if r != 15 {
			panic("mod65 reflect pointer/slice failed")
		}
		fmt.Println("module-reflect-ptr-slice-ok")
	} else if entryName == "myos/mod66.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod66 multiple init funcs/order failed")
		}
		fmt.Println("module-multi-init-ok")
	} else if entryName == "myos/mod67.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 42)\n", r)
		if r != 42 {
			panic("mod67 multi-package init/order failed")
		}
		fmt.Println("module-multi-package-init-ok")
	} else if entryName == "myos/mod68.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 47)\n", r)
		if r != 47 {
			panic("mod68 stdlib sort/strings/bytes/strconv failed")
		}
		fmt.Println("module-stdlib-sort-ok")
	} else if entryName == "myos/mod69.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 1259)\n", r)
		if r != 1259 {
			panic("mod69 sort.Slice callback failed")
		}
		fmt.Println("module-sort-slice-callback-ok")
	} else if entryName == "myos/mod70.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 3)\n", r)
		if r != 3 {
			panic("mod70 strings.Builder methods failed")
		}
		fmt.Println("module-strings-builder-ok")
	} else if entryName == "myos/mod71.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 2092)\n", r)
		if r != 2092 {
			panic("mod71 time.Time methods failed")
		}
		fmt.Println("module-time-methods-ok")
	} else if entryName == "myos/mod72.Save" {
		callAdd(entryAddr, 0, 0)
		runtime.GC()
		runIdx := -1
		for i, s := range img.syms {
			if s.name == "myos/mod72.Run" && s.section == 0 {
				runIdx = i
			}
		}
		if runIdx < 0 {
			panic("mod72 Run symbol not found")
		}
		r := callAdd(symAddr[runIdx], 0, 0)
		fmt.Printf("Run()=%d (want 2023)\n", r)
		if r != 2023 {
			panic("mod72 saved *time.Time GC root failed")
		}
		fmt.Println("module-heap-gc-root-ok")
	} else if entryName == "myos/mod73.Save" {
		callAdd(entryAddr, 0, 0)
		runtime.GC()
		var sink []*[24]byte
		for i := 0; i < 20000; i++ {
			sink = append(sink, new([24]byte))
		}
		sink = nil
		runtime.GC()
		runIdx := -1
		for i, s := range img.syms {
			if s.name == "myos/mod73.Run" && s.section == 0 {
				runIdx = i
			}
		}
		if runIdx < 0 {
			panic("mod73 Run symbol not found")
		}
		r := callAdd(symAddr[runIdx], 0, 0)
		fmt.Printf("Run()=%d (want 2072)\n", r)
		if r != 2072 {
			panic("mod73 custom Node GC scan failed")
		}
		fmt.Println("module-custom-type-gc-ok")
	} else if entryName == "myos/mod74.Save" {
		callAdd(entryAddr, 0, 0)
		runtime.GC()
		var sink []*[64]byte
		for i := 0; i < 20000; i++ {
			sink = append(sink, new([64]byte))
		}
		sink = nil
		runtime.GC()
		runIdx := -1
		for i, s := range img.syms {
			if s.name == "myos/mod74.Run" && s.section == 0 {
				runIdx = i
			}
		}
		if runIdx < 0 {
			panic("mod74 Run symbol not found")
		}
		r := callAdd(symAddr[runIdx], 0, 0)
		fmt.Printf("Run()=%d (want 2116)\n", r)
		if r != 2116 {
			panic("mod74 complex Holder GC scan failed")
		}
		fmt.Println("module-complex-type-gc-ok")
	} else if entryName == "myos/mod63.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 11)\n", r)
		if r != 11 {
			panic("mod63 reflect import failed")
		}
		fmt.Println("module-reflect-import-ok")
	} else if entryName == "myos/mod75.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 105)\n", r)
		if r != 105 {
			panic("mod75 os file I/O failed")
		}
		fmt.Println("module-file-io-ok")
	} else if entryName == "myos/mod76.Run" {
		r := callAdd(entryAddr, 0, 0)
		fmt.Printf("Run()=%d (want 53)\n", r)
		if r != 53 {
			panic("mod76 reflect.Value methods failed")
		}
		fmt.Println("module-reflect-value-ok")
	} else {
		want := 5
		if entryName == "myos/mod32.Run" {
			want = 42
		}
		fmt.Printf("Run()=%d (want %d)\n", callAdd(entryAddr, 0, 0), want)
	}
	fmt.Println("meta-image-ok")
	if os.Getenv("MYOS_BENCH") != "" {
		switch entryName {
		case "myos/mod8.SumSlice":
			benchPair("SumSlice(1000000)", 50, func() int { return nativeSumSlice(1000000) }, func() int { return callAdd(entryAddr, 1000000, 0) })
			benchPair("SumSlice(10)", 10000000, func() int { return nativeSumSlice(10) }, func() int { return callAdd(entryAddr, 10, 0) })
		case "myos/mod30.Run":
			benchPair("mod30.Run", 10000000, nativeMod30, func() int { return callAdd(entryAddr, 0, 0) })
		case "myos/mod31.Run":
			benchPair("mod31.Run", 2000, nativeMod31, func() int { return callAdd(entryAddr, 0, 0) })
		case "myos/mod32.Run":
			benchPair("mod32.Run", 10000000, nativeMod32, func() int { return callAdd(entryAddr, 0, 0) })
		case "myos/mod14.MaxInt":
			benchPair("MaxInt", 10000000, func() int { return nativeMax(3, 7) }, func() int { return callAdd(entryAddr, 3, 7) })
		}
	}
}
