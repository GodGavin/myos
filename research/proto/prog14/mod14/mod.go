package mod14

func Max[T int | int64](a, b T) T {
	if a > b {
		return a
	}
	return b
}

func MaxInt(a, b int) int { return Max(a, b) }
