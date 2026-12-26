// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"bytes"
	"cmd/internal/objabi"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"io"
	"sort"
	"cmd/link/internal/loader"
	"encoding/json"
	"os"
	"strings"
)

type myosManifestEntry struct {
	Name   string `json:"name"`
	Addr   int64 `json:"addr"`
	Size   int64 `json:"size"`
	Kind   uint8  `json:"kind"` // 1=type, 2=text, 3=data
	ABI    uint32 `json:"abi"`
	Sig    string `json:"sig,omitempty"`
}

type myosManifest struct {
	Version   int                 `json:"version"`
	BuildID   string              `json:"build_id,omitempty"`
	ABIDigest string              `json:"abi_digest,omitempty"`
	Entries   []myosManifestEntry `json:"entries"`
}

func myosABIDigest(entries []myosManifestEntry) string {
	sorted := append([]myosManifestEntry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Name != sorted[j].Name {
			return sorted[i].Name < sorted[j].Name
		}
		if sorted[i].Kind != sorted[j].Kind {
			return sorted[i].Kind < sorted[j].Kind
		}
		return sorted[i].ABI < sorted[j].ABI
	})
	h := sha256.New()
	var b [6]byte
	for _, e := range sorted {
		h.Write([]byte(e.Name))
		h.Write([]byte{0})
		b[0] = e.Kind
		binary.LittleEndian.PutUint32(b[1:5], e.ABI)
		b[5] = 0
		h.Write(b[:])
		h.Write([]byte(e.Sig))
		h.Write([]byte{0})
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func myosAlign4(n int) int { return (n + 3) &^ 3 }

// myosReadBuildID extracts the Go build ID from the linked executable using
// only standard-library packages, so it is safe during toolchain bootstrap.
func myosReadBuildID(path string) string {
	b, err := os.ReadFile(path)
	if err != nil || len(b) < 4 {
		return ""
	}
	if bytes.HasPrefix(b, []byte("\x7fELF")) {
		f, err := elf.Open(path)
		if err != nil {
			return ""
		}
		defer f.Close()
		for _, p := range f.Progs {
			if p.Type != elf.PT_NOTE {
				continue
			}
			data, err := io.ReadAll(p.Open())
			if err != nil {
				continue
			}
			for off := 0; off+12 <= len(data); {
				namesz := int(binary.LittleEndian.Uint32(data[off:]))
				descsz := int(binary.LittleEndian.Uint32(data[off+4:]))
				typ := binary.LittleEndian.Uint32(data[off+8:])
				off += 12
				nameEnd := off + namesz
				descStart := off + myosAlign4(namesz)
				descEnd := descStart + descsz
				if nameEnd > len(data) || descStart > len(data) || descEnd > len(data) {
					break
				}
				if string(data[off:nameEnd]) == "Go\x00\x00" && typ == 4 {
					return string(data[descStart:descEnd])
				}
				off = descStart + myosAlign4(descsz)
			}
		}
		return ""
	}
	prefix := []byte("\xff Go build ID: \"")
	end := []byte("\"\n \xff")
	i := bytes.Index(b, prefix)
	if i < 0 {
		return ""
	}
	rest := b[i+len(prefix):]
	j := bytes.Index(rest, end)
	if j < 0 {
		return ""
	}
	return string(rest[:j])
}

// myosWriteManifest writes the MyOS host export manifest after the linker has
// laid out and relocated all symbols. It currently records type descriptors;
// the loader uses it to resolve type:<name> exports without a hand-written
// per-type table.
func myosWriteManifest(ctxt *Link) {
	if *flagMyOSManifest == "" {
		return
	}
	man := myosManifest{Version: 1}
	man.BuildID = myosReadBuildID(*flagOutfile)
	hasABI1 := map[string]bool{}
	for i := 1; i < ctxt.loader.NDef(); i++ {
		s := loader.Sym(i)
		if ctxt.loader.SymVersion(s) == 1 && ctxt.loader.SymType(s).IsText() {
			hasABI1[ctxt.loader.SymName(s)] = true
		}
	}
	for i := 1; i < ctxt.loader.NDef(); i++ {
		s := loader.Sym(i)
		name := ctxt.loader.SymName(s)
		if name == "" {
			continue
		}
		version := ctxt.loader.SymVersion(s)
		var kind uint8
		switch {
		case strings.HasPrefix(name, "type:"):
			kind = 1
		case ctxt.loader.SymType(s).IsText():
			kind = 2
		case ctxt.loader.SymType(s).IsData():
			if version != 0 {
				continue
			}
			kind = 3
		default:
			continue
		}
		addr := ctxt.loader.SymValue(s)
		if ctxt.HeadType == objabi.Hwindows {
			addr -= PEBASE
		}
		sig := ""
		if gt := ctxt.loader.SymGoType(s); gt != 0 {
			if gn := ctxt.loader.SymName(gt); gn != "" {
				sig = gn
			}
		}
		man.Entries = append(man.Entries, myosManifestEntry{
			Name: name,
			Addr: addr,
			Size: ctxt.loader.SymSize(s),
			Kind: kind,
			ABI:  uint32(version),
			Sig:  sig,
		})
	}
	man.ABIDigest = myosABIDigest(man.Entries)
	b, err := json.Marshal(man)
	if err != nil {
		Exitf("myos manifest marshal: %v", err)
	}
	if err := os.WriteFile(*flagMyOSManifest, b, 0644); err != nil {
		Exitf("myos manifest write: %v", err)
	}
}
