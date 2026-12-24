package ld

import (
	"cmd/internal/buildid"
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
	Kind   uint8  `json:"kind"` // 1=type, 2=text, 3=data
	ABI    uint32 `json:"abi"`
}

type myosManifest struct {
	Version int                  `json:"version"`
	BuildID string               `json:"build_id,omitempty"`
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
	if id, err := buildid.ReadFile(*flagOutfile); err == nil {
		man.BuildID = id
	}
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
		man.Entries = append(man.Entries, myosManifestEntry{
			Name: name,
			Addr: addr,
			Size: ctxt.loader.SymSize(s),
			Kind: kind,
			ABI:  uint32(version),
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
