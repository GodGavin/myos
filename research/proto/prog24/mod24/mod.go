package mod24

func Run() int {
	m := make(map[int]int, 4)
	m[1] = 42
	return m[1]
}
