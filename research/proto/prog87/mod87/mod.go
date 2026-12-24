package mod87

import (
	"os"
	"time"
)

func Run() int {
	r, w, err := os.Pipe()
	if err != nil {
		return 1
	}
	done := make(chan error, 1)
	go func() {
		_, err := r.Read(make([]byte, 16))
		done <- err
	}()
	time.Sleep(5 * time.Millisecond)
	r.Close()
	err = <-done
	w.Close()
	if err == nil {
		return 2
	}
	return 42
}
