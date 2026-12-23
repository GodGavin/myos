package myoscore

import (
	"encoding/json"
	"os"
	"strings"
)

// ManifestEntry is one linker-emitted host symbol/type record.
type ManifestEntry struct {
	Name string `json:"name"`
	Addr int64  `json:"addr"`
	Size int64  `json:"size"`
	Kind uint8  `json:"kind"`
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
	for _, e := range m.Entries {
		if e.Kind != 1 && !strings.HasPrefix(e.Name, "type:") {
			continue
		}
		out[e.Name] = HostExport{ABI: 0, Addr: base + uintptr(uint64(e.Addr))}
	}
	return out
}
