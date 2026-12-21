package ossl

import "slices"

// Queue is a thread's error queue (ERR_STATE): the errors raised, oldest first, each with the marks
// ERR_set_mark left on it. Like OpenSSL's ring of ERR_NUM_ERRORS slots, it holds 15 errors and
// loses the oldest for a 16th.
type Queue struct {
	errs  []Raised
	marks []int
	// Legacy is whether the library context the thread's calls use has OpenSSL's legacy provider
	// loaded (node's --openssl-legacy-provider), for the ciphers of encrypted keys.
	Legacy bool
}

const queueSize = 15

// Raise is ERR_raise of each of rs in turn.
func (q *Queue) Raise(rs ...Raised) {
	for _, r := range rs {
		if len(q.errs) == queueSize {
			q.errs, q.marks = q.errs[1:], q.marks[1:]
		}
		q.errs = append(q.errs, r)
		q.marks = append(q.marks, 0)
	}
}

// raise raises the errors err holds.
func (q *Queue) raise(err error) {
	if e, ok := err.(*Error); ok {
		q.Raise(e.Errors()...)
	}
}

// SetMark is ERR_set_mark: a mark on the newest error, none on an empty queue.
func (q *Queue) SetMark() {
	if n := len(q.marks); n > 0 {
		q.marks[n-1]++
	}
}

// PopToMark is ERR_pop_to_mark: the errors raised since the newest mark go, and that mark. With no
// mark left, every error goes.
func (q *Queue) PopToMark() {
	n := len(q.errs)
	for n > 0 && q.marks[n-1] == 0 {
		n--
	}
	q.errs, q.marks = q.errs[:n], q.marks[:n]
	if n > 0 {
		q.marks[n-1]--
	}
}

// ClearLastMark is ERR_clear_last_mark: the newest mark goes, and the errors stay.
func (q *Queue) ClearLastMark() {
	for i := len(q.marks) - 1; i >= 0; i-- {
		if q.marks[i] > 0 {
			q.marks[i]--
			return
		}
	}
}

// Clear is ERR_clear_error.
func (q *Queue) Clear() { q.errs, q.marks = nil, nil }

func (q *Queue) Len() int { return len(q.errs) }

// Errors are the errors queued, oldest first.
func (q *Queue) Errors() []Raised { return slices.Clone(q.errs) }

// Take is ERR_get_error until the queue is empty: the errors it held, oldest first.
func (q *Queue) Take() []Raised {
	errs := q.errs
	q.Clear()
	return errs
}

// Peek is ERR_peek_error: the oldest error, ok false on an empty queue.
func (q *Queue) Peek() (r Raised, ok bool) {
	if len(q.errs) == 0 {
		return Raised{}, false
	}
	return q.errs[0], true
}

// peek is ERR_peek_error's code, 0 on an empty queue.
func (q *Queue) peek() uint32 {
	if len(q.errs) == 0 {
		return 0
	}
	return q.errs[0].Code()
}

// peekLast is ERR_peek_last_error's code, 0 on an empty queue.
func (q *Queue) peekLast() uint32 {
	if len(q.errs) == 0 {
		return 0
	}
	return q.errs[len(q.errs)-1].Code()
}

// errorOf is the error of rs, nil for none.
func errorOf(rs []Raised) error {
	if len(rs) == 0 {
		return nil
	}
	var err error = &Error{}
	for _, r := range rs {
		err = raise(err, r.Lib, r.Reason)
	}
	return err
}
