package mem

import "golang.org/x/sys/unix"

// adviseHuge asks the system to back reservation r with 2 MiB pages where it can. The arena is
// hundreds of megabytes read all over, and on 4 KiB pages a Next server on an Atom spent 6% of its
// cycles walking page tables for data; with huge pages, half of that and 2-3% of all cycles went.
// The cost: khugepaged may fill a huge page again around pages a sweep gave back (releasePages),
// while a 2 MiB range given back whole stays given back.
func adviseHuge(r []byte) { unix.Madvise(r, unix.MADV_HUGEPAGE) }

// hugeAfter is how far the heap grows before the arena asks for huge pages (Memory.advisedHuge).
const hugeAfter = 16 << 20
