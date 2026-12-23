package mod78

import (
	"bytes"
	"io"
	"os"
	"sync"
)

func Run() int {
	f, err := os.CreateTemp(".", "myos78-*")
	if err != nil {
		return 1
	}
	name := f.Name()
	defer os.Remove(name)
	defer f.Close()

	data := make([]byte, 1<<20)
	for i := range data {
		data[i] = byte(i*31 + 7)
	}
	if _, err := f.Write(data); err != nil {
		return 2
	}
	if err := f.Sync(); err != nil {
		return 3
	}

	// Concurrent ReadAt from disjoint offsets: exercises multiple in-flight
	// io_uring/IOCP reads on one file.
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			off := g * len(data) / 8
			n := len(data) / 8
			buf := make([]byte, n)
			got, err := f.ReadAt(buf, int64(off))
			if err != nil && err != io.EOF {
				errs <- err
				return
			}
			if got != n || !bytes.Equal(buf, data[off:off+n]) {
				errs <- io.ErrUnexpectedEOF
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for range errs {
		return 4
	}

	// Concurrent WriteAt to disjoint offsets, then verify by reading back.
	w2, err := os.CreateTemp(".", "myos78w-*")
	if err != nil {
		return 5
	}
	name2 := w2.Name()
	defer os.Remove(name2)
	defer w2.Close()
	if _, err := w2.Write(make([]byte, len(data))); err != nil {
		return 6
	}
	errs2 := make(chan error, 8)
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			off := g * len(data) / 8
			n := len(data) / 8
			if _, err := w2.WriteAt(data[off:off+n], int64(off)); err != nil {
				errs2 <- err
			}
		}(g)
	}
	wg.Wait()
	close(errs2)
	for range errs2 {
		return 7
	}
	got := make([]byte, len(data))
	if _, err := w2.ReadAt(got, 0); err != nil && err != io.EOF {
		return 8
	}
	if !bytes.Equal(got, data) {
		return 9
	}

	// Seek + ReadFull must observe the same contents.
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 10
	}
	got2 := make([]byte, len(data))
	if _, err := io.ReadFull(f, got2); err != nil || !bytes.Equal(got2, data) {
		return 11
	}

	// Error path: reading a closed file must fail.
	c, err := os.CreateTemp(".", "myos78c-*")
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
