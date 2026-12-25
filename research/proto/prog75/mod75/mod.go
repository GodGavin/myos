package mod75

import "os"

func Run() int {
	f, err := os.CreateTemp(".", "myos75-*")
	if err != nil {
		return 0
	}
	name := f.Name()
	n, err := f.Write([]byte("hello"))
	if err != nil || n != 5 {
		f.Close()
		os.Remove(name)
		return 1
	}
	if err := f.Close(); err != nil {
		os.Remove(name)
		return 2
	}
	data, err := os.ReadFile(name)
	if err != nil {
		os.Remove(name)
		return 3
	}
	if err := os.Remove(name); err != nil {
		return 4
	}
	if string(data) != "hello" {
		return 5
	}
	return len(data) + 100
}
