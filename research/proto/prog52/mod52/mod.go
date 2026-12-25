package mod52

import (
	"strconv"
	"strings"
)

func Run() int {
	t := strings.TrimSpace("  hello  ")
	if !strings.Contains(t, "ell") {
		return 0
	}
	u := strings.ReplaceAll(t, "l", "L")
	return len(u) + len(strconv.Itoa(42))
}
