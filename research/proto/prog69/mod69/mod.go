package mod69

import "sort"

func Run() int {
	a := []int{5, 2, 9, 1}
	sort.Slice(a, func(i, j int) bool { return a[i] < a[j] })
	return a[0]*1000 + a[1]*100 + a[2]*10 + a[3]
}
