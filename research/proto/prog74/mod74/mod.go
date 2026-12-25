package mod74

import "time"

type Node struct{ V int }

type Holder struct {
	Any any
	Sl  []int
	P   *Node
	T   *time.Time
}

var root *Holder

func Save() {
	t := time.Unix(1700000000, 0).UTC()
	n := &Node{V: 42}
	root = &Holder{Any: n, Sl: []int{7, 8, 9}, P: n, T: &t}
}

func Run() int {
	if root == nil || root.P == nil || root.T == nil || len(root.Sl) != 3 {
		return 0
	}
	n, ok := root.Any.(*Node)
	if !ok || n == nil {
		return 0
	}
	return n.V + root.P.V + root.T.Year() + root.Sl[2]
}
