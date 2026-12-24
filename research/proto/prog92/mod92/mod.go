package mod92

import (
	"regexp"
	"sort"
	"sync"
	"sync/atomic"
)

type Item struct {
	Name string
	N    int
}

func Run() int {
	items := []Item{{"b", 2}, {"a", 1}, {"c", 3}}
	sort.Slice(items, func(i, j int) bool { return items[i].N < items[j].N })
	re := regexp.MustCompile(`^[a-c]$`)
	for _, it := range items {
		if !re.MatchString(it.Name) {
			return 1
		}
	}
	var counter atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			counter.Add(1)
		}()
	}
	wg.Wait()
	if counter.Load() != 100 {
		return 2
	}
	if items[0].Name != "a" || items[2].Name != "c" {
		return 3
	}
	return 42
}
