package mod73

import "time"

type Node struct {
	Next *Node
	When *time.Time
	V    int
}

var root *Node

func Save() {
	t := time.Unix(1700000000, 0).UTC()
	n2 := &Node{When: &t, V: 42}
	n1 := &Node{Next: n2, V: 7}
	root = n1
}

func Run() int {
	if root == nil || root.Next == nil || root.Next.When == nil {
		return 0
	}
	return root.Next.When.Year() + root.V + root.Next.V
}
