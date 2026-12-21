package tunnel

import "sync"

// Window is how much data each side may send on a new stream before the
// other grants more (kind 4): a big upload slows down to the reader's
// pace instead of filling memory or being cut.
const Window = 256 << 10

// Flow is one end's count of a stream's windows, and what came for the
// connection here and is not written to it yet. Both ends keep one.
type Flow struct {
	mu   sync.Mutex
	cond *sync.Cond
	// credit is what this end may still send; room what the other may.
	credit, room int
	// owed was handed to the connection here and not granted back yet.
	owed  int
	queue [][]byte
	// ended: the other side closed, what is queued is still to be written.
	// closed: over, what is queued is dropped.
	ended, closed bool
}

// NewFlow is the flow of a stream just opened.
func NewFlow() *Flow {
	f := &Flow{credit: Window, room: Window}
	f.cond = sync.NewCond(&f.mu)
	return f
}

// Credit waits until this end may send, and says how much: 0 when the
// stream is over.
func (f *Flow) Credit() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	for f.credit == 0 && !f.closed && !f.ended {
		f.cond.Wait()
	}
	if f.closed || f.ended {
		return 0
	}
	return f.credit
}

// Spend takes n off what this end may send.
func (f *Flow) Spend(n int) {
	f.mu.Lock()
	f.credit -= n
	f.mu.Unlock()
}

// Grant is the other side saying it takes n more bytes.
func (f *Flow) Grant(n uint32) {
	f.mu.Lock()
	if n > 1<<30 || f.credit+int(n) > 1<<30 {
		f.credit = 1 << 30
	} else {
		f.credit += int(n)
	}
	f.mu.Unlock()
	f.cond.Broadcast()
}

// Push takes data that came for the connection here. It never waits (the
// WebSocket's reader calls it), and answers false when the other side sent
// more than it was granted.
func (f *Flow) Push(b []byte) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(b) > f.room {
		return false
	}
	if f.closed || f.ended {
		return true
	}
	f.room -= len(b)
	f.queue = append(f.queue, b)
	f.cond.Broadcast()
	return true
}

// Pop waits for the next data to write to the connection here; false when
// there is no more to come.
func (f *Flow) Pop() ([]byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for len(f.queue) == 0 && !f.closed && !f.ended {
		f.cond.Wait()
	}
	if f.closed || len(f.queue) == 0 {
		return nil, false
	}
	b := f.queue[0]
	f.queue = f.queue[1:]
	return b, true
}

// Wrote says n bytes were handed to the connection here, and answers how
// many to grant the other side now: nothing until half a window is owed.
func (f *Flow) Wrote(n int) uint32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.owed += n
	if f.owed < Window/2 {
		return 0
	}
	g := f.owed
	f.owed = 0
	f.room += g
	return uint32(g)
}

// End: the other side closed the stream. What is queued is still written.
func (f *Flow) End() {
	f.mu.Lock()
	f.ended = true
	f.mu.Unlock()
	f.cond.Broadcast()
}

// Close: the stream is over, and what is queued is dropped.
func (f *Flow) Close() {
	f.mu.Lock()
	f.closed, f.queue = true, nil
	f.mu.Unlock()
	f.cond.Broadcast()
}
