// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"cmd/internal/myosimg"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type metaManifest struct {
	Entries []struct {
		Name string `json:"name"`
		ABI  uint32 `json:"abi"`
		Sig  string `json:"sig"`
	} `json:"entries"`
}

func main() {
	if len(os.Args) < 4 {
		fmt.Fprintln(os.Stderr, "usage: myosimage2 <object.o[,object2.o...]> <entry-symbol> <out.myx> [target] [metadata-exe]")
		os.Exit(2)
	}
	entryName := os.Args[2]
	outPath := os.Args[3]
	target := "portable"
	if len(os.Args) > 4 {
		target = os.Args[4]
	}
	metadataExe := ""
	if len(os.Args) > 5 {
		metadataExe = os.Args[5]
	}
	sigByName := map[string]string{}
	abiByName := map[string]uint32{}
	if metadataExe != "" {
		if mb, err := os.ReadFile(metadataExe + ".myosmanifest"); err == nil {
			var mm metaManifest
			if err := json.Unmarshal(mb, &mm); err == nil {
				for _, e := range mm.Entries {
					if e.Sig != "" {
						sigByName[e.Name] = e.Sig
					}
					if e.ABI == 1 && e.Name != "runtime.morestack" && e.Name != "runtime.morestack_noctxt" {
						abiByName[e.Name] = 1
					}
				}
			}
		}
	}
	lookup := func(name string) (string, uint32) {
		return sigByName[name], abiByName[name]
	}
	var objects []string
	for _, p := range strings.Split(os.Args[1], ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			objects = append(objects, p)
		}
	}
	res, err := myosimg.Build(myosimg.Options{
		Objects:     objects,
		Entry:       entryName,
		Target:      target,
		MetadataExe: metadataExe,
		Lookup:      lookup,
	})
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(outPath, res.Data, 0644); err != nil {
		panic(err)
	}
	fmt.Printf("wrote %s: sections=2 symbols=%d imports=%d relocs=%d entry=%d text=%d data=%d\n",
		outPath, res.Symbols, res.Imports, res.Relocs, res.Entry, res.Text, res.DataLen)
}
