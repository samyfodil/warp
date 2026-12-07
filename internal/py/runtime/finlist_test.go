package runtime

import "testing"

// TestCoroutineListedOnce: a coroutine first run through the generator its __await__ returns is on
// the finalizer list once, as when awaited. Listed twice, it left an entry behind as it died, and the
// next collection took that entry for a live object to finalize and revived it with what it had let
// go of.
func TestCoroutineListedOnce(t *testing.T) {
	defer func(q bool) { zzFreeQuarantine = q }(zzFreeQuarantine)
	zzFreeQuarantine = true
	const src = `import gc, types

@types.coroutine
def pause():
    yield 1

async def co(n):
    items = [n] * 4
    await pause()
    return len(items)

done = 0
for i in range(20):
    c = co(i)
    w = c.__await__()
    w.send(None)
    done += c.cr_frame.f_locals["n"] == i
    if i % 2:
        try:
            w.send(None)
        except StopIteration as e:
            done += e.value
    del w, c
    gc.collect()
print(done)
`
	got, _ := runOptsProgram(t, "corolisted.py", src, Options{}, nil)
	if got != "60\n" {
		t.Fatalf("got %q", got)
	}
}
