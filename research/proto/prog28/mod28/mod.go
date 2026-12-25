package mod28

import "os"

func Run() int {
	b, err := os.ReadFile("research/verify/tmp/mod28data.txt")
	if err != nil {
		return -1
	}
	return len(b)
}
