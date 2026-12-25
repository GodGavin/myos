package mod8

func SumSlice(n int) int {
	s := make([]int, n)
	for i := range s {
		s[i] = i
	}
	sum := 0
	for _, v := range s {
		sum += v
	}
	return sum
}
