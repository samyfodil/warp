package ossl

import (
	_ "embed"
	"slices"
	"strings"
	"sync"
)

// objects_sn.txt is every short name of OpenSSL 3.0's object table (obj_mac.h's SN_ names), one a
// line in byte order.
//
//go:embed objects_sn.txt
var shortNameList string

var shortNames = sync.OnceValue(func() []string { return strings.Split(strings.TrimSuffix(shortNameList, "\n"), "\n") })

// KnownShortName reports whether OBJ_sn2nid finds sn: whether sn names an object, as written.
func KnownShortName(sn string) bool {
	_, ok := slices.BinarySearch(shortNames(), sn)
	return ok
}
