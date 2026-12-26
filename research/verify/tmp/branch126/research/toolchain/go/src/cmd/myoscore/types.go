// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package myoscore

import (
	"internal/abi"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"unsafe"
)

// HostExport is the loader-visible description of a host symbol or type.
// The OS-specific loader main fills in manual overrides and the manifest
// loader; the OS-independent export builders in this package produce the
// automatic entries.
type HostExport struct {
	ABI  uint32
	Addr uintptr
}

// HostTypePtr returns the *abi.Type address behind a reflect.Type.
func HostTypePtr(t reflect.Type) uintptr {
	return uintptr((*[2]unsafe.Pointer)(unsafe.Pointer(&t))[1])
}

// HostTypeKey builds the compiler-compatible "type:<key>" name for t using
// full package paths for named types and structural keys for composite types.
func HostTypeKey(t reflect.Type) string {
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
		return "*" + HostTypeKey(t.Elem())
	case reflect.Slice:
		return "[]" + HostTypeKey(t.Elem())
	case reflect.Array:
		return "[" + strconv.Itoa(t.Len()) + "]" + HostTypeKey(t.Elem())
	case reflect.Map:
		return "map[" + HostTypeKey(t.Key()) + "]" + HostTypeKey(t.Elem())
	case reflect.Chan:
		switch t.ChanDir() {
		case reflect.RecvDir:
			return "<-chan " + HostTypeKey(t.Elem())
		case reflect.SendDir:
			return "chan<- " + HostTypeKey(t.Elem())
		default:
			return "chan " + HostTypeKey(t.Elem())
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
				b.WriteString(HostTypeKey(t.In(i).Elem()))
			} else {
				b.WriteString(HostTypeKey(t.In(i)))
			}
		}
		b.WriteString(")")
		switch t.NumOut() {
		case 0:
		case 1:
			b.WriteString(" ")
			b.WriteString(HostTypeKey(t.Out(0)))
		default:
			b.WriteString(" (")
			for i := 0; i < t.NumOut(); i++ {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(HostTypeKey(t.Out(i)))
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
				b.WriteString(HostTypeKey(f.Type))
			} else {
				b.WriteString(f.Name)
				b.WriteString(" ")
				b.WriteString(HostTypeKey(f.Type))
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
					b.WriteString(HostTypeKey(m.Type.In(j).Elem()))
				} else {
					b.WriteString(HostTypeKey(m.Type.In(j)))
				}
			}
			b.WriteString(")")
			switch m.Type.NumOut() {
			case 0:
			case 1:
				b.WriteString(" ")
				b.WriteString(HostTypeKey(m.Type.Out(0)))
			default:
				b.WriteString(" (")
				for j := 0; j < m.Type.NumOut(); j++ {
					if j > 0 {
						b.WriteString(", ")
					}
					b.WriteString(HostTypeKey(m.Type.Out(j)))
				}
				b.WriteString(")")
			}
		}
		b.WriteString(" }")
		return b.String()
	}
	return t.String()
}

// HostTypeExports enumerates the host's runtime typelinks and returns the
// canonical "type:<key>" export table. Both the full-path key and reflect's
// short type string are provided when they differ.
func HostTypeExports() map[string]HostExport {
	out := map[string]HostExport{}
	// Predeclared types and the two predeclared interfaces are not guaranteed
	// to appear in runtime typelinks, so seed them explicitly.
	builtin := []reflect.Type{
		reflect.TypeOf(false),
		reflect.TypeOf(int(0)),
		reflect.TypeOf(int8(0)),
		reflect.TypeOf(int16(0)),
		reflect.TypeOf(int32(0)),
		reflect.TypeOf(int64(0)),
		reflect.TypeOf(uint(0)),
		reflect.TypeOf(uint8(0)),
		reflect.TypeOf(uint16(0)),
		reflect.TypeOf(uint32(0)),
		reflect.TypeOf(uint64(0)),
		reflect.TypeOf(uintptr(0)),
		reflect.TypeOf(float32(0)),
		reflect.TypeOf(float64(0)),
		reflect.TypeOf(complex64(0)),
		reflect.TypeOf(complex128(0)),
		reflect.TypeOf(""),
		reflect.TypeOf(unsafe.Pointer(nil)),
		reflect.TypeOf((*any)(nil)).Elem(),
		reflect.TypeOf((*error)(nil)).Elem(),
	}
	for _, t := range builtin {
		out["type:"+HostTypeKey(t)] = HostExport{ABI: 0, Addr: HostTypePtr(t)}
	}
	for _, p := range runtime.MyOSHostTypes() {
		t := reflect.MyOSTypeFromABI((*abi.Type)(p))
		if t == nil {
			continue
		}
		addr := HostTypePtr(t)
		key := HostTypeKey(t)
		out["type:"+key] = HostExport{ABI: 0, Addr: addr}
		if s := t.String(); s != key {
			out["type:"+s] = HostExport{ABI: 0, Addr: addr}
		}
	}
	return out
}

// AutoSymbolExports turns the OS loader's host symbol table into export
// entries. The manual table in the OS loader remains a fallback for symbols
// that are not present in the host binary (for example loader-owned stubs).
func AutoSymbolExports(syms map[string]uintptr) map[string]HostExport {
	out := make(map[string]HostExport, len(syms))
	for name, addr := range syms {
		if name == "" || addr == 0 {
			continue
		}
		out[name] = HostExport{ABI: 0, Addr: addr}
	}
	return out
}

// BuildHostExports merges automatic symbol exports, canonical host type
// exports, the linker manifest, and OS-specific manual entries. It rejects
// zero-address exports so a missing host symbol fails at load time.
func BuildHostExports(syms map[string]uintptr, hostBase uintptr, manifest *Manifest, manual map[string]HostExport) map[string]HostExport {
	exports := make(map[string]HostExport)
	for name, exp := range AutoSymbolExports(syms) {
		exports[name] = exp
	}
	for name, exp := range HostTypeExports() {
		exports[name] = exp
	}
	if manifest != nil {
		for name, exp := range manifest.Exports(hostBase) {
			exports[name] = exp
		}
	}
	for name, exp := range manual {
		exports[name] = exp
	}
	for name, exp := range exports {
		if exp.Addr == 0 {
			panic("host export has zero address: " + name)
		}
	}
	return exports
}
