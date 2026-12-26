package myoscore

// ModuleItabLinkRange reports no host-heap itab link slice for Go 1.27: itabs
// live inside the module's contiguous types region, which the loader already
// skips as part of the module mapping.
func ModuleItabLinkRange(md *ModuleData) (lo, hi uintptr) {
	return 0, 0
}
