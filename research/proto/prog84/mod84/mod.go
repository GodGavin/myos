package mod84

import (
	"os"
	"sync"
	"time"
)

func Run() int {
	f, err := os.CreateTemp(".", "myos84-*")
	if err != nil {
		return 1
	}
	name := f.Name()
	defer os.Remove(name)
	data := make([]byte, 1<<20)
	for i := range data {
		data[i] = byte(i*7 + 3)
	}
	if _, err := f.Write(data); err != nil {
		return 2
	}
	if err := f.Sync(); err != nil {
		return 3
	}

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			buf := make([]byte, 4096)
			for j := 0; j < 2000; j++ {
				_, _ = f.ReadAt(buf, int64((j*4096)%len(data)))
			}
		}(g)
	}
	time.Sleep(time.Millisecond)
	f.Close()
	wg.Wait()

	if _, err := f.ReadAt(make([]byte, 8), 0); err == nil {
		return 4
	}
	return 42
}
