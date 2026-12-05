// Package hdrhistogram is HdrHistogram_c (node's deps/histogram, src/hdr_histogram.c), the part
// node's Histogram uses: counts of int64 values in buckets of 2^n sub-buckets, a value kept to a
// set number of significant decimal digits over a set range.
package hdrhistogram

import (
	"math"
	"math/bits"
)

// A Histogram is hdr_histogram, without the normalizing offset node never sets.
type Histogram struct {
	unitMagnitude               int32
	subBucketHalfCountMagnitude int32
	subBucketHalfCount          int32
	subBucketCount              int32
	subBucketMask               int64
	minValue                    int64
	maxValue                    int64
	totalCount                  int64
	counts                      []int64
}

// New is hdr_init: values from lowest (at least 1) to highest (at least twice lowest), to figures
// (1 to 5) significant digits. It reports false for a range or precision hdr_init rejects.
func New(lowest, highest int64, figures int32) (*Histogram, bool) {
	if lowest < 1 || figures < 1 || figures > 5 || lowest*2 > highest {
		return nil, false
	}
	largest := 2 * int64(math.Pow10(int(figures)))
	magnitude := int32(math.Ceil(math.Log(float64(largest)) / math.Log(2)))
	h := &Histogram{
		subBucketHalfCountMagnitude: max(magnitude, 1) - 1,
		unitMagnitude:               int32(math.Log(float64(lowest)) / math.Log(2)),
	}
	h.subBucketCount = int32(math.Pow(2, float64(h.subBucketHalfCountMagnitude+1)))
	h.subBucketHalfCount = h.subBucketCount / 2
	h.subBucketMask = int64(h.subBucketCount-1) << h.unitMagnitude
	if h.unitMagnitude+h.subBucketHalfCountMagnitude > 61 {
		return nil, false
	}
	buckets := bucketsToCover(highest, h.subBucketCount, h.unitMagnitude)
	h.counts = make([]int64, (buckets+1)*h.subBucketHalfCount)
	h.Reset()
	return h, true
}

func bucketsToCover(value int64, subBucketCount, unitMagnitude int32) int32 {
	smallestUntrackable := int64(subBucketCount) << unitMagnitude
	n := int32(1)
	for smallestUntrackable <= value {
		if smallestUntrackable > math.MaxInt64/2 {
			return n + 1
		}
		smallestUntrackable <<= 1
		n++
	}
	return n
}

// Reset is hdr_reset: no values.
func (h *Histogram) Reset() {
	h.totalCount, h.minValue, h.maxValue = 0, math.MaxInt64, 0
	clear(h.counts)
}

func (h *Histogram) bucketIndex(v int64) int32 {
	pow2ceiling := 64 - int32(bits.LeadingZeros64(uint64(v|h.subBucketMask)))
	return pow2ceiling - h.unitMagnitude - (h.subBucketHalfCountMagnitude + 1)
}

func (h *Histogram) subBucketIndex(v int64, bucket int32) int32 {
	return int32(v >> (bucket + h.unitMagnitude))
}

func (h *Histogram) indexFor(v int64) int32 {
	bucket := h.bucketIndex(v)
	return (bucket+1)<<h.subBucketHalfCountMagnitude + h.subBucketIndex(v, bucket) - h.subBucketHalfCount
}

func (h *Histogram) valueAt(index int32) int64 {
	bucket := index>>h.subBucketHalfCountMagnitude - 1
	sub := index&(h.subBucketHalfCount-1) + h.subBucketHalfCount
	if bucket < 0 {
		sub -= h.subBucketHalfCount
		bucket = 0
	}
	return int64(sub) << (bucket + h.unitMagnitude)
}

func (h *Histogram) lowestEquivalent(v int64) int64 {
	bucket := h.bucketIndex(v)
	return int64(h.subBucketIndex(v, bucket)) << (bucket + h.unitMagnitude)
}

func (h *Histogram) rangeSize(v int64) int64 {
	bucket := h.bucketIndex(v)
	if h.subBucketIndex(v, bucket) >= h.subBucketCount {
		bucket++
	}
	return int64(1) << (h.unitMagnitude + bucket)
}

func (h *Histogram) highestEquivalent(v int64) int64 {
	return h.lowestEquivalent(v) + h.rangeSize(v) - 1
}

func (h *Histogram) medianEquivalent(v int64) int64 {
	return h.lowestEquivalent(v) + h.rangeSize(v)>>1
}

// Record is hdr_record_value: false for a value out of the range.
func (h *Histogram) Record(v int64) bool { return h.recordN(v, 1) }

func (h *Histogram) recordN(v, n int64) bool {
	if v < 0 {
		return false
	}
	i := h.indexFor(v)
	if i < 0 || int(i) >= len(h.counts) {
		return false
	}
	h.counts[i] += n
	h.totalCount += n
	if v < h.minValue && v != 0 {
		h.minValue = v
	}
	if v > h.maxValue {
		h.maxValue = v
	}
	return true
}

// Add is hdr_add: from's values recorded into h, returning how many fell out of h's range.
func (h *Histogram) Add(from *Histogram) int64 {
	var dropped, seen int64
	total := from.totalCount
	for i := 0; seen < total && i < len(from.counts); i++ {
		n := from.counts[i]
		seen += n
		if n != 0 && !h.recordN(from.valueAt(int32(i)), n) {
			dropped += n
		}
	}
	return dropped
}

// Max is hdr_max: the highest value equivalent to the largest recorded, 0 for none.
func (h *Histogram) Max() int64 {
	if h.maxValue == 0 {
		return 0
	}
	return h.highestEquivalent(h.maxValue)
}

// Min is hdr_min: the lowest value equivalent to the smallest recorded, MaxInt64 for none.
func (h *Histogram) Min() int64 {
	if h.counts[0] > 0 {
		return 0
	}
	if h.minValue == math.MaxInt64 {
		return math.MaxInt64
	}
	return h.lowestEquivalent(h.minValue)
}

// ValueAtPercentile is hdr_value_at_percentile.
func (h *Histogram) ValueAtPercentile(p float64) int64 {
	req := 100.0
	if p < 100 {
		req = p
	}
	want := max(int64(req/100*float64(h.totalCount)+0.5), 1)
	var v, sum int64
	for i, n := range h.counts {
		if sum += n; sum >= want {
			v = h.valueAt(int32(i))
			break
		}
	}
	if p == 0 {
		return h.lowestEquivalent(v)
	}
	return h.highestEquivalent(v)
}

// Mean is hdr_mean: NaN for no values.
func (h *Histogram) Mean() float64 {
	var total, count int64
	for i := 0; i < len(h.counts) && count < h.totalCount; i++ {
		if n := h.counts[i]; n != 0 {
			count += n
			total += n * h.medianEquivalent(h.valueAt(int32(i)))
		}
	}
	return float64(total) / float64(h.totalCount)
}

// Stddev is hdr_stddev: NaN for no values.
func (h *Histogram) Stddev() float64 {
	mean := h.Mean()
	var dev2 float64
	for i, n := range h.counts {
		if n != 0 {
			dev := float64(h.medianEquivalent(h.valueAt(int32(i)))) - mean
			dev2 += float64(dev * dev * float64(n)) // the conversion keeps the multiply from fusing into the add
		}
	}
	return math.Sqrt(dev2 / float64(h.totalCount))
}

// Percentiles is the walk of hdr_iter_percentile_init with one tick per half distance, which node's
// Histogram::Percentiles reports: fn(percentile, value) at the percentiles 0, 50, 75, 87.5, ... that
// the recorded values reach, the value the lowest of its bucket, then 100.
func (h *Histogram) Percentiles(fn func(percentile float64, value int64)) {
	it := percentileIter{h: h, index: -1, total: h.totalCount}
	for it.next() {
		fn(it.percentile, it.value)
	}
}

type percentileIter struct {
	h                 *Histogram
	index             int32
	total, cumulative int64
	count, value      int64
	seenLast          bool
	percentile, to    float64
}

// move is basic_iter_next.
func (it *percentileIter) move() bool {
	if it.cumulative >= it.total || int(it.index) >= len(it.h.counts) {
		return false
	}
	it.index++
	if int(it.index) < len(it.h.counts) {
		it.count = it.h.counts[it.index]
		it.cumulative += it.count
		it.value = it.h.valueAt(it.index)
	}
	return true
}

// next is percentile_iter_next.
func (it *percentileIter) next() bool {
	if it.cumulative >= it.total {
		if it.seenLast {
			return false
		}
		it.seenLast, it.percentile = true, 100
		return true
	}
	if it.index == -1 && !it.move() {
		return false
	}
	for {
		current := 100 * float64(it.cumulative) / float64(it.h.totalCount)
		if it.count != 0 && it.to <= current {
			it.percentile = it.to
			halfDistance := math.Pow(2, float64(int64(math.Log(100/(100-it.to))/math.Log(2))+1))
			it.to += 100 / float64(int64(halfDistance))
			return true
		}
		if !it.move() {
			return true
		}
	}
}
