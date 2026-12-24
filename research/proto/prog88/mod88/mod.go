package mod88

import "os"

const size = 4 << 20

func Run() int {
	f, err := os.CreateTemp(".", "myos88-*")
	if err != nil {
		return -1
	}
	name := f.Name()
	defer os.Remove(name)
	buf := make([]byte, size)
	for i := range buf {
		buf[i] = byte(i*3 + 1)
	}
	if _, err := f.Write(buf); err != nil {
		f.Close()
		return -2
	}
	if err := f.Close(); err != nil {
		return -3
	}
	b, err := os.ReadFile(name)
	if err != nil {
		return -4
	}
	if len(b) != size {
		return -5
	}
	return len(b)
}
