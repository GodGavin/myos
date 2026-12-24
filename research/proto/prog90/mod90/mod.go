package mod90

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

type T struct {
	A int    `json:"a"`
	B string `json:"b"`
}

func Run() int {
	b, err := json.Marshal(T{A: 7, B: "myos"})
	if err != nil {
		return 1
	}
	var t T
	if err := json.Unmarshal(b, &t); err != nil {
		return 2
	}
	if t.A != 7 || t.B != "myos" {
		return 3
	}
	sum := sha256.Sum256([]byte("myos"))
	if hex.EncodeToString(sum[:])[:8] != "58dbccb7" {
		return 4
	}
	return 42
}
