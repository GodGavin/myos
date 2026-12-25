package mod67

import "myos/mod67/sub"

var offset = sub.Base + 2

func Run() int {
	return sub.Add(offset - 40)
}
