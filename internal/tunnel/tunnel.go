// Package tunnel is Vicent's end of the tunnel to a Brine session
// (docs/brine-embed.md, "The session's own backend"): the ports that
// listen in the session's container are listened on here, on loopback, and
// every connection to one becomes a stream to Brine, which dials that port
// in that session's container. So the copy of an app talks to the same API
// and database as the session's own preview.
//
// Brine opens the tunnel (a WebSocket to Vicent) and says which ports;
// Vicent never dials out, and never chooses an address: a stream names a
// port of the list, and nothing else.
//
// The wire, over WebSocket messages, is the one Brine's side keeps too:
//
//	text, JSON, Brine -> Vicent:
//	  {"ports":[5432,8000]}    the whole list, at the start and each time it changes
//	text, JSON, Vicent -> Brine (Brine ignores it; it is there to read in a log):
//	  {"listening":[{"port":5432,"ok":true},{"port":8000,"ok":false,"reason":"…"}]}
//	binary: kind (1 byte), stream (4 bytes, big-endian), payload
//	  1 open   Vicent -> Brine   the port, 2 bytes big-endian. No answer: data may follow at once
//	  2 data   both ways         1 to 32768 bytes
//	  3 close  either side       empty. For a stream nobody knows, ignored
//	  4 window both ways         4 bytes big-endian: how many more bytes of data the sender takes
//
// Each side may send 256 KiB of data on a new stream, and after that only
// what the other granted with 4; data beyond it closes the stream. A side
// grants as it hands bytes to its own connection, so a slow reader slows
// the sender down, and one stream never holds up the others.
//
// Vicent numbers the streams. Brine refuses one (a port not of the list,
// the 65th stream, nothing answering) by closing it at once. There is no
// half-close: when the program here stops sending, the stream is closed.
//
// The WebSocket ends with 1000 from Vicent when the project closed (Brine
// does not come back), and with another code when something broke (Brine
// comes back, and sends the ports and the settings again).
package tunnel

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/saltbe-dev/vicent/internal/ws"
)

// Limits.
const (
	MaxPorts   = 32
	MaxStreams = 64
	chunk      = 32 << 10
)

// Idle is how long a stream may be silent before it is closed, and Alive
// how long the tunnel itself may be.
var (
	Idle  = 5 * time.Minute
	Alive = 90 * time.Second
	// Linger is how long a stream stays for an answer after the program
	// here said it has no more to send.
	Linger = 10 * time.Second
)

// Port is one port of the session, as it is here.
type Port struct {
	Port int `json:"port"`
	// OK: Vicent listens on it.
	OK bool `json:"ok"`
	// Reason says why not.
	Reason string `json:"reason,omitempty"`
}

type control struct {
	Ports     *[]int `json:"ports,omitempty"`
	Listening []Port `json:"listening,omitempty"`
}

// The kinds of binary message.
const (
	KindOpen   = 1
	KindData   = 2
	KindClose  = 3
	KindWindow = 4
	head       = 5 // kind, stream
)

// Frame writes the start of a binary message into b (at least 5 bytes).
func Frame(b []byte, kind byte, id uint32) {
	b[0] = kind
	binary.BigEndian.PutUint32(b[1:], id)
}

// Tunnel is one session's tunnel.
type Tunnel struct {
	// Skip names the ports Vicent keeps for itself (its own two, the dev
	// server's): never listened on for the session.
	Skip func(port int) string
	// OnPorts is called when the list of ports changed.
	OnPorts func([]Port)

	conn *ws.Conn

	mu        sync.Mutex
	listeners map[int][]net.Listener
	ports     []Port
	streams   map[uint32]*stream
	next      uint32
	closed    bool
	broken    bool // it did not end because the project closed
}

type stream struct {
	id   uint32
	c    net.Conn
	flow *Flow
	last time.Time
	mu   sync.Mutex
	done bool
}

// fresh: something passed less than d ago, and the stream is not over.
func (st *stream) fresh(d time.Duration) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return !st.done && time.Since(st.last) < d
}

func (st *stream) touch() {
	st.mu.Lock()
	st.last = time.Now()
	st.mu.Unlock()
}

// New makes the tunnel over a WebSocket Brine opened.
func New(conn *ws.Conn) *Tunnel {
	return &Tunnel{conn: conn, listeners: map[int][]net.Listener{}, streams: map[uint32]*stream{}}
}

// Ports is the list as it is now.
func (t *Tunnel) Ports() []Port {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]Port{}, t.ports...)
}

func (t *Tunnel) send(c control) error {
	b, _ := json.Marshal(c)
	return t.conn.Write(ws.Text, b)
}

// Serve runs the tunnel until it ends: Brine closed it, it fell silent, or
// Close was called. Every listener and stream is closed when it returns.
func (t *Tunnel) Serve() error {
	defer t.Close()
	stop := make(chan struct{})
	defer close(stop)
	go t.keep(stop)
	for {
		_ = t.conn.SetReadDeadline(time.Now().Add(Alive))
		kind, data, err := t.conn.Read()
		if err != nil {
			t.mu.Lock()
			t.broken = !t.closed
			t.mu.Unlock()
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if kind == ws.Binary {
			if len(data) < head {
				continue
			}
			st := t.stream(binary.BigEndian.Uint32(data[1:]))
			if st == nil {
				continue // a stream that is over: nothing to do
			}
			switch data[0] {
			case KindData:
				if len(data)-head > chunk {
					t.mu.Lock()
					t.broken = true
					t.mu.Unlock()
					return errors.New("tunnel: a message larger than the wire allows")
				}
				st.touch()
				// Queued for the stream's own writer: this reader waits for no stream.
				if !st.flow.Push(data[head:]) {
					t.drop(st, true) // more than it was granted
				}
			case KindWindow:
				if len(data) == head+4 {
					st.flow.Grant(binary.BigEndian.Uint32(data[head:]))
				}
			case KindClose:
				t.end(st)
			}
			continue
		}
		var c control
		if json.Unmarshal(data, &c) == nil && c.Ports != nil {
			t.listen(*c.Ports)
		}
	}
}

// keep pings Brine and closes streams that fell silent.
func (t *Tunnel) keep(stop chan struct{}) {
	tick := time.NewTicker(Alive / 3)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		if t.conn.Ping() != nil {
			return
		}
		t.mu.Lock()
		var idle []*stream
		for _, st := range t.streams {
			st.mu.Lock()
			if time.Since(st.last) > Idle {
				idle = append(idle, st)
			}
			st.mu.Unlock()
		}
		t.mu.Unlock()
		for _, st := range idle {
			t.drop(st, true)
		}
	}
}

func (t *Tunnel) stream(id uint32) *stream {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.streams[id]
}

// end is Brine closing a stream: what it sent before is still written to
// the connection here, which is then closed (drain).
func (t *Tunnel) end(st *stream) {
	st.mu.Lock()
	was := st.done
	st.done = true
	st.mu.Unlock()
	if was {
		return
	}
	t.mu.Lock()
	delete(t.streams, st.id)
	t.mu.Unlock()
	st.flow.End()
}

// drain writes what came for a stream to its connection, at the
// connection's pace, and grants Brine more as it goes.
func (t *Tunnel) drain(st *stream) {
	for {
		b, ok := st.flow.Pop()
		if !ok {
			break
		}
		_ = st.c.SetWriteDeadline(time.Now().Add(Idle))
		if _, err := st.c.Write(b); err != nil {
			t.drop(st, true)
			return
		}
		st.touch()
		if g := st.flow.Wrote(len(b)); g > 0 {
			var w [head + 4]byte
			Frame(w[:], KindWindow, st.id)
			binary.BigEndian.PutUint32(w[head:], g)
			if t.conn.Write(ws.Binary, w[:]) != nil {
				t.drop(st, false)
				return
			}
		}
	}
	st.c.Close()
}

// drop ends a stream; tell: Brine does not know yet.
func (t *Tunnel) drop(st *stream, tell bool) {
	st.mu.Lock()
	was := st.done
	st.done = true
	st.mu.Unlock()
	if was {
		return
	}
	t.mu.Lock()
	delete(t.streams, st.id)
	t.mu.Unlock()
	st.flow.Close()
	st.c.Close()
	if tell {
		var b [head]byte
		Frame(b[:], KindClose, st.id)
		_ = t.conn.Write(ws.Binary, b[:])
	}
}

// listen makes the listeners match the list Brine sent.
func (t *Tunnel) listen(want []int) {
	if len(want) > MaxPorts {
		want = want[:MaxPorts]
	}
	wanted := map[int]bool{}
	for _, p := range want {
		if p > 0 && p < 65536 {
			wanted[p] = true
		}
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	for p, ls := range t.listeners {
		if !wanted[p] {
			for _, l := range ls {
				l.Close()
			}
			delete(t.listeners, p)
		}
	}
	var out []Port
	for p := range wanted {
		if len(t.listeners[p]) > 0 {
			out = append(out, Port{Port: p, OK: true})
			continue
		}
		if t.Skip != nil {
			if why := t.Skip(p); why != "" {
				out = append(out, Port{Port: p, Reason: why})
				continue
			}
		}
		var ls []net.Listener
		var first error
		for _, host := range []string{"127.0.0.1", "::1"} {
			l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(p)))
			if err != nil {
				if host == "127.0.0.1" {
					first = err
					break // without 127.0.0.1 the port is not the session's here
				}
				continue
			}
			ls = append(ls, l)
		}
		if first != nil {
			out = append(out, Port{Port: p, Reason: "something else in Vicent's container already listens on this port"})
			continue
		}
		t.listeners[p] = ls
		for _, l := range ls {
			go t.accept(l, p)
		}
		out = append(out, Port{Port: p, OK: true})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	t.ports = out
	t.mu.Unlock()
	_ = t.send(control{Listening: append([]Port{}, out...)})
	if t.OnPorts != nil {
		t.OnPorts(out)
	}
}

func (t *Tunnel) accept(l net.Listener, port int) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go t.carry(c, port)
	}
}

// carry takes one connection made here to a session's port across.
func (t *Tunnel) carry(c net.Conn, port int) {
	t.mu.Lock()
	if t.closed || len(t.streams) >= MaxStreams {
		t.mu.Unlock()
		c.Close()
		return
	}
	t.next++
	if t.next == 0 {
		t.next = 1
	}
	for t.streams[t.next] != nil || t.next == 0 {
		t.next++
	}
	st := &stream{id: t.next, c: c, flow: NewFlow(), last: time.Now()}
	t.streams[st.id] = st
	t.mu.Unlock()
	buf := make([]byte, head+chunk)
	Frame(buf, KindOpen, st.id)
	binary.BigEndian.PutUint16(buf[head:], uint16(port))
	if t.conn.Write(ws.Binary, buf[:head+2]) != nil {
		t.drop(st, false)
		return
	}
	go t.drain(st)
	Frame(buf, KindData, st.id)
	for {
		// Only what Brine has room for: the program here waits with it.
		room := st.flow.Credit()
		if room == 0 {
			t.drop(st, true) // over (told already when Brine closed it)
			return
		}
		n, err := c.Read(buf[head : head+min(room, chunk)])
		if n > 0 {
			st.flow.Spend(n)
			st.touch()
			if t.conn.Write(ws.Binary, buf[:head+n]) != nil {
				t.drop(st, false)
				return
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				// The wire has no half-close, and a program that is done
				// sending may still wait for its answer: the stream stays
				// while the answer comes, and a little longer.
				for st.fresh(Linger) {
					time.Sleep(Linger / 10)
				}
			}
			t.drop(st, true)
			return
		}
	}
}

// Close ends the tunnel: no listener and no stream is left.
func (t *Tunnel) Close() {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	t.closed = true
	for p, ls := range t.listeners {
		for _, l := range ls {
			l.Close()
		}
		delete(t.listeners, p)
	}
	streams := make([]*stream, 0, len(t.streams))
	for _, st := range t.streams {
		streams = append(streams, st)
	}
	t.ports = nil
	t.mu.Unlock()
	for _, st := range streams {
		t.drop(st, false)
	}
	if t.broken {
		_ = t.conn.CloseWith(1011)
	} else {
		_ = t.conn.Close()
	}
	if t.OnPorts != nil {
		t.OnPorts(nil)
	}
}
