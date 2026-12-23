package ld

import (
	"cmd/internal/objabi"
	"cmd/link/internal/loader"
	"encoding/json"
	"os"
	"strings"
)

type myosManifestEntry struct {
	Name   string `json:"name"`
	Addr   int64 `json:"addr"`
	Size   int64 `json:"size"`
	Kind   uint8  `json:"kind"` // 1 = type descriptor
}

type myosManifest struct {
	Version int                  `json:"version"`
	Entries []myosManifestEntry  `json:"entries"`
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
	for i := 1; i < ctxt.loader.NDef(); i++ {
		s := loader.Sym(i)
		name := ctxt.loader.SymName(s)
		if !strings.HasPrefix(name, "type:") {
			continue
		}
		addr := ctxt.loader.SymValue(s)
		if ctxt.HeadType == objabi.Hwindows {
			addr -= PEBASE
		}
		man.Entries = append(man.Entries, myosManifestEntry{
			Name: name,
			Addr: addr,
			Size: ctxt.loader.SymSize(s),
			Kind: 1,
		})
	}
	b, err := json.Marshal(man)
	if err != nil {
		Exitf("myos manifest marshal: %v", err)
	}
	if err := os.WriteFile(*flagMyOSManifest, b, 0644); err != nil {
		Exitf("myos manifest write: %v", err)
	}
}
