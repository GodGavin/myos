package mod31

import "os"

func Run() int {
	b, err := os.ReadFile("mod28data.txt")
	if err != nil {
		return -1
	}
	return len(b)
}
