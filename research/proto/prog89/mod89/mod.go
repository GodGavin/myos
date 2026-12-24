package mod89

import (
	"context"
	"errors"
	"sync"
	"time"
)

func Run() int {
	var mu sync.Mutex
	var wg sync.WaitGroup
	sum := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			mu.Lock()
			sum += i
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	if sum != 28 {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	select {
	case <-ctx.Done():
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return 2
		}
	case <-time.After(100 * time.Millisecond):
		return 3
	}
	return 42
}
