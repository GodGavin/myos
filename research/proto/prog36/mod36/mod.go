package mod36

func Run() int {
	m := make(map[int]int, 4)
	m[1] = 42
	m[2] = 7
	delete(m, 1)
	sum := 0
	for k, v := range m {
		sum += k + v
	}
	return sum
}
