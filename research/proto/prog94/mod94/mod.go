package mod94

import (
	"crypto/rand"
	"encoding/base64"
)

func Run() int {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return 1
	}
	s := base64.StdEncoding.EncodeToString(b)
	dec, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return 2
	}
	if len(dec) != len(b) {
		return 3
	}
	return 42
}
