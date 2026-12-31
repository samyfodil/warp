package js

import (
	"math"

	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/value"
)

// A FastPath is machine code a host function can carry (SetFastPath), V8's fast API call: a call of
// the function from compiled code runs it, and it answers the calls it can and hands the others to
// the Go function, which must answer every call the same way. Each path says what it answers and
// what it reads from its FastPathData.
type FastPath uint8

const (
	// FastValidateFunction is a validator of its first argument, as node's validateFunction: it
	// answers undefined when the argument is a function, the Go function throwing otherwise.
	FastValidateFunction FastPath = iota + 1
	// FastEncodeInto is TextEncoder.prototype.encodeInto(source, destination) on a receiver whose
	// first own entry is the data's Brand (set first, in its constructor): source a string,
	// destination a Uint8Array, not length-tracking, over a fixed, writable buffer. As much of source
	// as fits is written as UTF-8, whole code points only, a lone surrogate as U+FFFD, and the
	// answer is a new object of two properties, named Keys[0] and Keys[1]: the UTF-16 code units read
	// and the bytes written.
	FastEncodeInto
	// FastEncode is TextEncoder.prototype.encode(source) on a receiver whose first own entry is the
	// data's Brand: source a string of at most 4,096 bytes, the answer a new Uint8Array of the
	// Runtime's realm over a new ArrayBuffer holding its UTF-8, a lone surrogate as U+FFFD.
	FastEncode
	// FastTraceSync is diagnostics_channel's TracingChannel.prototype.traceSync(fn, context, thisArg,
	// ...args) when no channel has subscribers: a call of fn with thisArg and the arguments past it,
	// made as Function.prototype.call makes one. Keys are the five channel properties (start, end,
	// asyncStart, asyncEnd, error) and hasSubscribers; Values the tracing channel prototype and its
	// hasSubscribers getter, then the inactive channel prototype and its hasSubscribers getter, which
	// answers false. The path answers for a receiver of exactly the five channel properties whose
	// prototype and hasSubscribers getter are those, and channels undefined, null or objects with no
	// hasSubscribers of their own whose prototype and getter are the inactive channel's.
	FastTraceSync
	// FastFieldBits is a step on the first argument's internal field Values[0] (SetInternalField), a
	// Number of flag bits, that clears the bits Values[1] and answers undefined, the Go function
	// answering when the field has one of the bits Values[2] (what it does then besides). A react to
	// (React) whose handler it is runs in the job queue's machine code: an internal field is read as
	// the first entry of an object given its fields (SetInternalFieldCount) first.
	FastFieldBits
	// FastStreamStarted is a readable stream controller's start step, the controller the first
	// argument: it sets the bit Values[1] of its flags (the internal field Values[0], a Number) and
	// answers undefined when the controller is not to pull: a close is requested (bit Values[2]), its
	// stream (field Values[3]) is not readable (the stream's flags' bits Values[4] are not Values[5]),
	// or no reader (the stream's field Values[6]) has requests (the reader's field Values[7] is
	// positive) and its high-water mark (field Values[8]) is not positive. The Go function answers
	// the others. It runs in the job queue's machine code as FastFieldBits does.
	FastStreamStarted
	// FastWritableStarted is a writable stream controller's start step, the controller the first
	// argument: it sets the bit Values[1] of its flags (field Values[0]) and answers undefined when it
	// has no write to start: its stream (field Values[2]) has one in flight (the stream's field
	// Values[3] is not undefined), or is not erroring (the stream's flags' bits Values[4] are not
	// Values[5]) and its queue is empty (its fields Values[6] and Values[7], the queue's head and
	// count, are equal). It runs in the job queue's machine code as FastFieldBits does.
	FastWritableStarted
	// FastSinkWrote is a writable stream controller's steps when its sink's write fulfills
	// (WritableStreamFinishInFlightWrite, DequeueValue, the backpressure update and
	// WritableStreamDefaultControllerAdvanceQueue), the controller the first argument, answered
	// undefined for a write that leaves the queue empty: the write's promise (the stream's field
	// Values[1]; the stream the controller's field Values[0]) fulfilled with undefined and the field
	// undefined; the queue (the controller's fields Values[8], an Array, Values[9] its head,
	// Values[10] its count, Values[11] its total) emptied; the stream's backpressure bit (Values[7]
	// of its flags, field Values[4]) set as the high-water mark (field Values[13]) less the total
	// says, and the writer's ready promise (the stream's field Values[14], the promise its field
	// Values[15]) fulfilled when that ends backpressure. The Go function answers a stream that is not
	// writable (its flags' bits Values[5] are not Values[6]) or has a close queued or in flight (fields
	// Values[2] and Values[3]), a queue with sizes (field Values[12]) or more entries, and a write
	// that makes backpressure. It runs in the job queue's machine code as FastFieldBits does.
	FastSinkWrote
	// FastQueueCallback is a callback queue's enqueue, as node's process.nextTick(callback): a call of
	// one function argument is queued on Values[0], a queue NewCallbackQueue made, as QueueCallback
	// queues it with no arguments, and the answer is undefined. Other calls are the Go function's.
	FastQueueCallback
	// FastPipeRead is a pipe's read once its writer is ready, the pipe's state the first argument
	// (ReadableStreamDefaultReaderRead with the state the read request), answered undefined for a
	// readable stream that is not a byte stream and has an empty queue: a state shutting down (its
	// flags, field Values[0], with bit Values[1]) does nothing; else its reader (field Values[2]) gets
	// the state pushed on its requests (field Values[11], an Array; their count field Values[12] one
	// more), its stream (the reader's field Values[3]) the disturbed bit Values[7] in its flags, and
	// the controller (the stream's field Values[8]; its queue's head and count fields Values[9] and
	// Values[10] equal) its pull when needed: none when a close is requested (bit Values[13]) or it has
	// not started (Values[14]), the pull-again bit (Values[16]) when it is pulling (Values[15]), else
	// the pulling bit and the pull of a TransformStream's readable side, its algorithm field
	// (Values[17]) the number Values[18] and the TransformStream its field Values[19]: that one's
	// backpressure-change promise (field Values[20]) fulfilled and replaced by a new one, its
	// backpressure bit (Values[21]) cleared and its set bit (Values[22]) set, and the new promise
	// reacted to (React) with Values[23] and Values[24], the controller bound. The stream readable is
	// its flags' bits Values[4] being Values[5]; a byte stream has bit Values[6]. The Go function
	// answers the others. It runs in the job queue's machine code as FastFieldBits does.
	FastPipeRead
	// FastQueueJob is a callable job's enqueue, as node's queueMicrotask(callback): one function
	// argument is queued as QueueJob queues it, and the answer is undefined. Other calls are the Go
	// function's.
	FastQueueJob
	// FastSinkClosed is a writable stream's steps when its sink's close fulfills
	// (WritableStreamFinishInFlightClose), the stream the first argument, answered undefined for a
	// writable stream (its flags, field Values[1], with the bits Values[2] being Values[3]): the close's
	// promise (field Values[0]) fulfilled with undefined and the field undefined, the flags' bits
	// Values[2] made Values[4], and the closed promise (field Values[6]) of its writer (field Values[5])
	// fulfilled after it. The Go function answers the others, an erroring stream among them. It runs in
	// the job queue's machine code as FastFieldBits does.
	FastSinkClosed
	// FastInstanceOf is first argument instanceof Values[0], a function, as node's Buffer.isBuffer(b)
	// answers it: OrdinaryHasInstance when the function has no Symbol.hasInstance of its own or on its
	// chain short of Function.prototype, whose own is the intrinsic. The Go function answers the others
	// (and a call with no argument).
	FastInstanceOf
	// FastFieldTest is a getter that tests flag bits, V8's field accessor (an AccessorInfo that reads a
	// field) as opposed to a callback: Keys[0] names a plain own property of the receiver holding an
	// object given its fields (SetInternalFieldCount) first, whose internal field Values[0] is a Number
	// of flag bits, and the answer is the Boolean (bits & Values[1]) == Values[2] && (bits & Values[3]) !=
	// Values[4]; a mask of 0 with the value 1 is a clause that always holds. The object has exactly
	// Values[5] fields. With a second key, the answer is true only when the test holds on that
	// property's object too, which has Values[6] fields. A property read of the getter from machine
	// code answers it with no call. The Go function answers every other read (no such property, an
	// accessor or inherited one, a state with another number of fields or no Number there), and every
	// call of the getter as a function.
	FastFieldTest
	// FastFieldRead is a getter that caches its answer in an internal field of its receiver, V8's
	// field accessor again: the receiver an object given its fields (SetInternalFieldCount) first,
	// the answer its internal field Values[0] once that is not undefined. The receiver has exactly
	// Values[1] fields and, in the field Values[2], the value Values[3], which only the host's own
	// objects hold. A property read of the getter from machine code answers it with no call. The Go
	// function answers every other read and fills the field; it and every writer of what the field
	// caches keep the field undefined or right.
	FastFieldRead
)

// FastPathData is what a fast path reads besides its call: the private key its receiver carries,
// the names of the properties it reads or answers with, and the objects it compares with.
type FastPathData struct {
	Brand  Private
	Keys   []string
	Values []Value
}

// SetFastPath gives host function fn the fast path fp, reading data.
func (r *Runtime) SetFastPath(fn Value, fp FastPath, data FastPathData) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	k, want, values := jitcore.NumHand, 0, 0
	switch fp {
	case FastValidateFunction:
		k = jitcore.HandValidateFunction
	case FastEncodeInto:
		k, want = jitcore.HandEncodeInto, 2
	case FastEncode:
		k = jitcore.HandEncode
	case FastTraceSync:
		k, want, values = jitcore.HandTraceSync, 6, 4
	case FastFieldBits:
		k, values = jitcore.HandFieldBits, 3
	case FastStreamStarted:
		k, values = jitcore.HandStreamStarted, 9
	case FastWritableStarted:
		k, values = jitcore.HandWritableStarted, 8
	case FastSinkWrote:
		k, values = jitcore.HandSinkWrote, 16
	case FastQueueCallback:
		k, values = jitcore.HandQueueCallback, 1
	case FastPipeRead:
		k, values = jitcore.HandPipeRead, 25
	case FastQueueJob:
		k = jitcore.HandQueueJob
	case FastSinkClosed:
		k, values = jitcore.HandSinkClosed, 7
	case FastInstanceOf:
		k, values = jitcore.HandIsInstance, 1
	case FastFieldTest:
		k, want, values = jitcore.HandFieldGetter, 1, 6
	case FastFieldRead:
		k, values = jitcore.HandFieldRead, 4
	}
	fields := fp == FastFieldBits || fp == FastStreamStarted || fp == FastWritableStarted || fp == FastSinkWrote ||
		fp == FastPipeRead || fp == FastSinkClosed || fp == FastFieldTest || fp == FastFieldRead
	if k == jitcore.NumHand {
		return r.ThrowTypeError("SetFastPath: unknown fast path")
	}
	if fp == FastFieldTest && len(data.Keys) == 2 {
		want, values = 2, 7
	}
	if len(data.Keys) != want || len(data.Values) != values {
		return r.ThrowTypeError("SetFastPath: the fast path takes a different number of keys or values")
	}
	f, err := r.raw(fn)
	if err != nil {
		return err
	}
	vals := []value.Value{value.Undefined}
	if fields {
		key, err := r.vm.InternalFieldsKey()
		if err != nil {
			return r.engineErr(err)
		}
		vals[0] = key
	}
	if data.Brand != (Private{}) {
		ref, err := r.privateKey(data.Brand)
		if err != nil {
			return r.engineErr(err)
		}
		vals[0] = value.NewString(ref)
	}
	for _, name := range data.Keys {
		key, err := r.vm.InternKey(name)
		if err != nil {
			return r.engineErr(err)
		}
		vals = append(vals, key)
	}
	if fp == FastEncode {
		u8, ab := r.vm.Uint8ArrayProtos()
		vals = append(vals, u8, ab)
	}
	var second value.Value
	if fp == FastFieldTest && len(data.Keys) == 2 {
		second = vals[len(vals)-1]
		vals = vals[:len(vals)-1]
	}
	for i, v := range data.Values {
		x, err := r.raw(v)
		if err != nil {
			return err
		}
		if fp == FastInstanceOf && !x.IsFunction() {
			return r.ThrowTypeError("SetFastPath: FastInstanceOf takes a function")
		}
		if fp == FastPipeRead && i >= 23 {
			if !x.IsFunction() {
				return r.ThrowTypeError("SetFastPath: FastPipeRead reacts with functions")
			}
		} else if fp == FastFieldRead && i == 3 {
			// The brand is any value.
		} else if fields {
			// The kernel reads them as Numbers: fields' indexes and bit masks.
			n := x.Number()
			if !x.IsNumber() || n < 0 || n > math.MaxInt32 || n != math.Trunc(n) {
				return r.ThrowTypeError("SetFastPath: the fast path takes integers")
			}
			x = value.Number(n)
		}
		vals = append(vals, x)
	}
	if want == 2 && fp == FastFieldTest {
		vals = append(vals, second)
	}
	return r.convertErr(r.vm.SetHostKernel(f, k, vals))
}

// ClearFastPath takes host function fn's fast path away: its Go function answers every call.
func (r *Runtime) ClearFastPath(fn Value) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	f, err := r.raw(fn)
	if err != nil {
		return err
	}
	r.vm.ClearHostKernel(f)
	return nil
}
