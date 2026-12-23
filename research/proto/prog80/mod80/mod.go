package mod80

import (
	"bytes"
	"io"
	"os"
	"sync"
)

func Run() int {
	const n = 320
	const chunk = 4096
	const size = n * chunk

	f, err := os.CreateTemp(".", "myos80-*")
	if err != nil {
		return 1
	}
	name := f.Name()
	defer os.Remove(name)
	defer f.Close()

	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i*13 + 5)
	}
	if _, err := f.Write(data); err != nil {
		return 2
	}
	if err := f.Sync(); err != nil {
		return 3
	}

	// More concurrent operations than the io_uring SQ/CQ ring entries.
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for g := 0; g < n; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			buf := make([]byte, chunk)
			got, err := f.ReadAt(buf, int64(g*chunk))
			if err != nil && err != io.EOF {
				errs <- err
				return
			}
			if got != chunk || !bytes.Equal(buf, data[g*chunk:(g+1)*chunk]) {
				errs <- io.ErrUnexpectedEOF
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for range errs {
		return 4
	}

	w2, err := os.CreateTemp(".", "myos80w-*")
	if err != nil {
		return 5
	}
	name2 := w2.Name()
	defer os.Remove(name2)
	defer w2.Close()
	if _, err := w2.Write(make([]byte, size)); err != nil {
		return 6
	}
	errs2 := make(chan error, n)
	for g := 0; g < n; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			if _, err := w2.WriteAt(data[g*chunk:(g+1)*chunk], int64(g*chunk)); err != nil {
				errs2 <- err
			}
		}(g)
	}
	wg.Wait()
	close(errs2)
	for range errs2 {
		return 7
	}
	got := make([]byte, size)
	if _, err := w2.ReadAt(got, 0); err != nil && err != io.EOF {
		return 8
	}
	if !bytes.Equal(got, data) {
		return 9
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 10
	}
	got2 := make([]byte, size)
	if _, err := io.ReadFull(f, got2); err != nil || !bytes.Equal(got2, data) {
		return 11
	}

	c, err := os.CreateTemp(".", "myos80c-*")
	if err != nil {
		return 12
	}
	cname := c.Name()
	c.Close()
	os.Remove(cname)
	if _, err := c.Read(make([]byte, 16)); err == nil {
		return 13
	}
	return 0
}
