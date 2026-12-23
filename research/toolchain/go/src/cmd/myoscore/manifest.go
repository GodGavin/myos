package myoscore

import (
	"encoding/json"
	"os"
)

// ManifestEntry is one linker-emitted host symbol/type record.
type ManifestEntry struct {
	Name string `json:"name"`
	Addr int64  `json:"addr"`
	Size int64  `json:"size"`
	Kind uint8  `json:"kind"`
	ABI  uint32 `json:"abi"`
}

// Manifest is the build-time host export manifest emitted by the patched Go
// linker (-myosmanifest). It is optional: if absent the loader falls back to
// runtime symbol/typelink introspection.
type Manifest struct {
	Version int             `json:"version"`
	Entries []ManifestEntry `json:"entries"`
}

// LoadManifest reads a manifest file. A missing/unreadable file returns nil so
// the loader can fall back to automatic runtime export discovery.
func LoadManifest(path string) *Manifest {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil
	}
	return &m
}

// Exports converts type entries in the manifest into loader exports. Addr in
// the manifest is the linker-time virtual address; base is the runtime load
// bias computed by the OS loader.
func (m *Manifest) Exports(base uintptr) map[string]HostExport {
	out := map[string]HostExport{}
	if m == nil {
		return out
	}
	versions := map[string]uint32{}
	for _, e := range m.Entries {
		if e.Name == "" || e.Addr == 0 {
			continue
		}
		// Prefer the ABIInternal version of a text symbol; module images
		// carry ABI 0 in their import records but call ABIInternal code.
		if prev, ok := versions[e.Name]; ok {
			if prev == 1 || e.ABI != 1 {
				continue
			}
		}
		versions[e.Name] = e.ABI
		out[e.Name] = HostExport{ABI: 0, Addr: base + uintptr(uint64(e.Addr))}
	}
	return out
}
