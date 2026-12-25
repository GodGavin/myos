package mod11b

import _ "unsafe"

//go:linkname upper strings.ToUpper
func upper(s string) string

func Upper(s string) string { return upper(s) }
