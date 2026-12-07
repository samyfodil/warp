package heap

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The ordered hash table (value.HT*): buckets, insertion-ordered data entries, collision chains.

// HtGeom caches a table's geometry so a chain walk does not re-read the header on every step.
type HtGeom struct {
	Ref         uint32
	BucketCount uint32
	DataCap     uint32
	Stride      uint32
	DataBase    uint32
	ChainsBase  uint32
}

func (h *Heap) HtGeometry(table uint32) HtGeom {
	g := HtGeom{
		Ref:         table,
		BucketCount: h.ReadU32(table, value.HTBucketCntOff),
		DataCap:     h.ReadU32(table, value.HTDataCapOff),
		Stride:      h.ReadU32(table, value.HTStrideOff),
	}
	g.DataBase = HtDataBase(g.BucketCount)
	g.ChainsBase = g.DataBase + g.DataCap*g.Stride
	return g
}

// NewHashTable allocates an empty table cell (all buckets empty) with the given tag and capacities.
func (h *Heap) NewHashTable(tag uint8, bucketCount, dataCap, stride uint32) (uint32, error) {
	body := HtDataBase(bucketCount) + dataCap*stride + dataCap*4
	cell, err := h.Mem.Alloc(tag, body)
	if err != nil {
		return 0, err
	}
	c := uint32(cell)
	h.Mem.WriteU32(cell, value.HTDataCapOff, dataCap)
	h.Mem.WriteU32(cell, value.HTBucketCntOff, bucketCount)
	h.Mem.WriteU32(cell, value.HTStrideOff, stride)
	for b := uint32(0); b < bucketCount; b++ {
		h.HtSetBucket(c, b, value.HTEmpty)
	}
	return c, nil
}

// A table's buckets, chains and counts are entry indices and sizes, which name no cell: their writes
// take no write barrier, which would have the next minor collection trace every entry of an old
// table an insert of a value that needs none linked (mem.Barrier). The keys and values take it.

func (h *Heap) HtBucket(table, b uint32) uint32 { return h.ReadU32(table, int(value.HTHeaderSize+b*4)) }
func (h *Heap) HtSetBucket(table, b, idx uint32) {
	h.Mem.WriteU32(mem.Ref(table), int(value.HTHeaderSize+b*4), idx)
}
func (h *Heap) HtChain(table, chainsBase, i uint32) uint32 {
	return h.ReadU32(table, int(chainsBase+i*4))
}
func (h *Heap) HtSetChain(table, chainsBase, i, next uint32) {
	h.Mem.WriteU32(mem.Ref(table), int(chainsBase+i*4), next)
}
func (h *Heap) HtSetKey(table, dataBase, stride, i uint32, k value.Value) {
	h.WriteCellValue(table, int(dataBase+i*stride), k)
}
func (h *Heap) HtSetValue(table, dataBase, stride, i uint32, v value.Value) {
	h.WriteCellValue(table, int(dataBase+i*stride+16), v)
}

// HtHash and HtSetHash read and write a hashed table's stored hash of entry i.
func (h *Heap) HtHash(g HtGeom, i uint32) uint64 {
	return h.Mem.ReadU64(mem.Ref(g.Ref), int(g.DataBase+i*g.Stride+g.Stride-8))
}
func (h *Heap) HtSetHash(g HtGeom, i uint32, hash uint64) {
	h.Mem.WriteU64(mem.Ref(g.Ref), int(g.DataBase+i*g.Stride+g.Stride-8), hash)
}

// HtLink puts entry i at the head of the chain of the bucket its hash selects.
func (h *Heap) HtLink(g HtGeom, i, hash uint32) {
	b := hash & (g.BucketCount - 1)
	h.HtSetChain(g.Ref, g.ChainsBase, i, h.HtBucket(g.Ref, b))
	h.HtSetBucket(g.Ref, b, i)
}

// HtMetaOff is the body offset of the u32 pad after a table's buckets, which every even bucket count
// leaves free (value.PyKeysGeneral).
func HtMetaOff(bucketCount uint32) int { return int(value.HTHeaderSize + 4*bucketCount) }

// HtCompactTo rebuilds a hashed table into a new cell of bucketCount buckets with room for dataCap
// entries, at least the live count: the live entries in order, tombstones dropped, buckets rebuilt
// from the stored hashes. The caller repoints the owner at the returned table.
func (h *Heap) HtCompactTo(oldTable, bucketCount, dataCap uint32) (uint32, error) {
	tag := h.Mem.Cell(mem.Ref(oldTable)).Tag
	old := h.HtGeometry(oldTable)
	used := h.ReadU32(oldTable, value.HTUsedOff)
	t, err := h.NewHashTable(tag, bucketCount, dataCap, old.Stride)
	if err != nil {
		return 0, err
	}
	g := h.HtGeometry(t)
	ob, nb := h.Mem.Body(mem.Ref(oldTable)), h.Mem.Body(mem.Ref(t))
	live := uint32(0)
	for i := uint32(0); i < used; i++ {
		if h.HtKey(oldTable, old.DataBase, old.Stride, i).IsMissing() {
			continue
		}
		copy(nb[g.DataBase+live*g.Stride:], ob[old.DataBase+i*old.Stride:old.DataBase+(i+1)*old.Stride])
		h.HtLink(g, live, uint32(h.HtHash(g, live)))
		live++
	}
	h.Mem.WriteU32(mem.Ref(t), value.HTUsedOff, live)
	h.Mem.WriteU32(mem.Ref(t), value.HTSizeOff, live)
	return t, nil
}
