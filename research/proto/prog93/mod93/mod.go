package mod93

import (
	"bytes"
	"compress/gzip"
	"io"
)

func Run() int {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	data := bytes.Repeat([]byte("myos-gzip-"), 1000)
	if _, err := zw.Write(data); err != nil {
		return 1
	}
	if err := zw.Close(); err != nil {
		return 2
	}
	zr, err := gzip.NewReader(&buf)
	if err != nil {
		return 3
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		return 4
	}
	zr.Close()
	if !bytes.Equal(out, data) {
		return 5
	}
	return 42
}
