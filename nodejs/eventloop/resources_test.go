package eventloop

import (
	"strconv"
	"strings"
	"testing"
)

// Forgetting a wrap allocates nothing and keeps the others in the order they were made, however many
// are open; forgetting one twice changes nothing.
func TestResourcesForget(t *testing.T) {
	var l resources
	recs := make([]*resource, 10000)
	for i := range recs {
		recs[i] = &resource{name: strconv.Itoa(i)}
		l.push(recs[i])
	}
	allocs := testing.AllocsPerRun(1, func() {
		for i := 0; i < len(recs); i += 2 {
			l.remove(recs[i])
		}
	})
	if allocs != 0 {
		t.Fatalf("forgetting allocated %v times", allocs)
	}
	l.remove(recs[len(recs)-1])
	var names []string
	l.each(func(res *resource) error {
		names = append(names, res.name)
		return nil
	})
	if len(names) != len(recs)/2-1 || names[0] != "1" || names[1] != "3" || names[len(names)-1] != strconv.Itoa(len(recs)-3) {
		t.Fatalf("left %d: %s ... %s", len(names), strings.Join(names[:2], ","), names[len(names)-1])
	}
	for _, res := range recs {
		l.remove(res)
	}
	if l.head != nil || l.tail != nil {
		t.Fatal("list not empty")
	}
}
