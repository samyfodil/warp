package compiler

// A nameList is a set of names in the order they were first added.
type nameList struct {
	list []string
	set  map[string]struct{}
}

// add appends name unless the list holds it.
func (n *nameList) add(name string) {
	if n.has(name) {
		return
	}
	if n.set == nil {
		n.set = map[string]struct{}{}
	}
	n.set[name] = struct{}{}
	n.list = append(n.list, name)
}

func (n *nameList) has(name string) bool {
	_, ok := n.set[name]
	return ok
}
