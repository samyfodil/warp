package js

import (
	"errors"
	"testing"
	"time"
)

func TestPostAwait(t *testing.T) {
	r := newRT(t, WithManualJobs())
	err := r.Set("fetchLater", func(n int) (Value, error) {
		p, resolve, reject, err := r.NewPromise()
		if err != nil {
			return Value{}, err
		}
		go func() {
			time.Sleep(10 * time.Millisecond)
			r.Post(func() {
				settle, v := resolve, any(n*2)
				if n < 0 {
					settle, v = reject, "negative"
				}
				if err := settle(v); err != nil {
					t.Error(err)
				}
			})
		}()
		return p, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := r.RunString(`fetchLater(21).then(v => v + 0)`)
	if err != nil {
		t.Fatal(err)
	}
	v, err := r.Await(p, time.Now().Add(5*time.Second))
	if err != nil || v.tInt(t) != 42 {
		t.Fatalf("Await = %v, %v", v, err)
	}

	p, err = r.RunString(`fetchLater(-1)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.Await(p, time.Now().Add(5*time.Second))
	var ex *Exception
	if !errors.As(err, &ex) {
		t.Fatalf("rejection err = %v, want *Exception", err)
	}

	p, _, _, err = r.NewPromise()
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.Await(p, time.Now().Add(20*time.Millisecond))
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("pending err = %v, want ErrTimeout", err)
	}
}
