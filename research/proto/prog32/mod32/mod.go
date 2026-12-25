package mod32

import (
	"strconv"
	"strings"
)

func Run() int {
	s := strings.ToUpper("hello")
	n := strconv.Itoa(42)
	if strings.HasPrefix(s, "HELLO") && len(n) == 2 {
		return 42
	}
	return -1
}
