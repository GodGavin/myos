package mod86

var seed = 1

// Run performs a deterministic compute loop with no host calls.
func Run() int {
	x := seed
	for i := 0; i < 1<<22; i++ {
		x = (x*3 + i) ^ (i >> 2)
	}
	return x
}
