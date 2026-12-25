package ld

import (
	"cmd/internal/myosimg"
	"flag"
	"os"
	"strings"
)

var (
	flagMyOSOut        = flag.String("myosout", "", "write MyOS module image to `file`")
	flagMyOSModuleObjs = flag.String("myosmoduleobjs", "", "comma-separated module object files for -myosout")
	flagMyOSEntry      = flag.String("myosentry", "", "entry symbol for -myosout")
	flagMyOSTarget     = flag.String("myostarget", "portable", "target for -myosout")
)

// myosWriteImage lets the linker emit the module .myx container from the same
// link that produced the pclntab/rodata, instead of requiring a separate
// myosimage2 pass. Module text/data/relocs still come from the original module
// object files; import type-signature identities come from the linked loader.
func myosWriteImage(ctxt *Link) {
	if *flagMyOSOut == "" {
		return
	}
	lookup := func(name string) (string, uint32) {
		s1 := ctxt.loader.Lookup(name, 1)
		s0 := ctxt.loader.Lookup(name, 0)
		sig := ""
		if s1 != 0 {
			if gt := ctxt.loader.SymGoType(s1); gt != 0 {
				sig = ctxt.loader.SymName(gt)
			}
		}
		if sig == "" && s0 != 0 {
			if gt := ctxt.loader.SymGoType(s0); gt != 0 {
				sig = ctxt.loader.SymName(gt)
			}
		}
		abi := uint32(0)
		if s1 != 0 && name != "runtime.morestack" && name != "runtime.morestack_noctxt" {
			abi = 1
		}
		return sig, abi
	}
	var objs []string
	for _, p := range strings.Split(*flagMyOSModuleObjs, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			objs = append(objs, p)
		}
	}
	res, err := myosimg.Build(myosimg.Options{
		Objects:     objs,
		Entry:       *flagMyOSEntry,
		Target:      *flagMyOSTarget,
		MetadataExe: *flagOutfile,
		Lookup:      lookup,
	})
	if err != nil {
		Exitf("myosout: %v", err)
	}
	if err := os.WriteFile(*flagMyOSOut, res.Data, 0644); err != nil {
		Exitf("myosout write: %v", err)
	}
}
