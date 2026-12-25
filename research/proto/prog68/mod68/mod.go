package mod68

import (
	"bytes"
	"sort"
	"strconv"
	"strings"
)

func Run() int {
	a := []int{5, 2, 9, 1}
	sort.Ints(a)
	parts := strings.Split("a,b,c", ",")
	eq := bytes.Equal([]byte("x"), []byte("x"))
	n, _ := strconv.Atoi("42")
	sum := a[0] + len(parts) + n
	if eq {
		sum++
	}
	return sum
}
