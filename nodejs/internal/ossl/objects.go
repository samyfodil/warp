package ossl

import (
	_ "embed"
	"slices"
	"strings"
	"sync"
)

// objects.txt is the short name of each NID of OpenSSL 3.0's object table (obj_dat.h's nid_objs),
// one a line, and an empty line for a NID it leaves unused.
//
//go:embed objects.txt
var objectList string

var objects = sync.OnceValue(func() []string { return strings.Split(strings.TrimSuffix(objectList, "\n"), "\n") })

var shortNames = sync.OnceValue(func() []string {
	names := slices.DeleteFunc(slices.Clone(objects()), func(sn string) bool { return sn == "" })
	slices.Sort(names)
	return names
})

// KnownShortName reports whether OBJ_sn2nid finds sn: whether sn names an object, as written.
func KnownShortName(sn string) bool {
	_, ok := slices.BinarySearch(shortNames(), sn)
	return ok
}

// ShortName is OBJ_nid2sn: the short name of nid, or false. A NID the table leaves unused raises
// OBJ's "unknown nid" on q; one outside it raises nothing, as no object was ever added.
func ShortName(q *Queue, nid int) (string, bool) {
	objs := objects()
	if nid < 0 || nid >= len(objs) {
		return "", false
	}
	if objs[nid] == "" {
		q.Raise(Raised{LibOBJ, "unknown nid"})
		return "", false
	}
	return objs[nid], true
}
