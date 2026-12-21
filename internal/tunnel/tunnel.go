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
// The wire, over WebSocket messages:
//
//	text, JSON:
//	  Brine  -> Vicent  {"ports":[3000,5432]}            the whole list, each time it changes
//	  Vicent -> Brine   {"listening":[{"port":3000,"ok":true},{"port":5432,"ok":false,"reason":"…"}]}
//	  Vicent -> Brine   {"open":7,"port":3000}           a new stream, numbered by Vicent
//	  Brine  -> Vicent  {"opened":7}                     the port answered
//	  either            {"end":7}                        no more data this way
//	  either            {"close":7,"reason":"…"}         the stream is over
//	binary:
//	  4 bytes, the stream's number (big-endian), then up to 32 KiB of its data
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
	Open      uint32 `json:"open,omitempty"`
	Port      int    `json:"port,omitempty"`
	Opened    uint32 `json:"opened,omitempty"`
	End       uint32 `json:"end,omitempty"`
	Close     uint32 `json:"close,omitempty"`
	Reason    string `json:"reason,omitempty"`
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
}

type stream struct {
	id   uint32
	c    net.Conn
	open chan struct{} // closed when Brine says the port answered
	once sync.Once
	last time.Time
	mu   sync.Mutex
	done bool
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
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if kind == ws.Binary {
			if len(data) < 4 {
				continue
			}
			if st := t.stream(binary.BigEndian.Uint32(data)); st != nil {
				st.touch()
				_ = st.c.SetWriteDeadline(time.Now().Add(time.Minute))
				if _, err := st.c.Write(data[4:]); err != nil {
					t.drop(st, "the connection here closed", true)
				}
			}
			continue
		}
		var c control
		if json.Unmarshal(data, &c) != nil {
			continue
		}
		switch {
		case c.Ports != nil:
			t.listen(*c.Ports)
		case c.Opened != 0:
			if st := t.stream(c.Opened); st != nil {
				st.once.Do(func() { close(st.open) })
			}
		case c.End != 0:
			if st := t.stream(c.End); st != nil {
				if tc, ok := st.c.(*net.TCPConn); ok {
					_ = tc.CloseWrite()
				}
			}
		case c.Close != 0:
			if st := t.stream(c.Close); st != nil {
				t.drop(st, "", false)
			}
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
			t.drop(st, "idle", true)
		}
	}
}

func (t *Tunnel) stream(id uint32) *stream {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.streams[id]
}

// drop ends a stream; tell: Brine does not know yet.
func (t *Tunnel) drop(st *stream, reason string, tell bool) {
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
	st.c.Close()
	st.once.Do(func() { close(st.open) })
	if tell {
		_ = t.send(control{Close: st.id, Reason: reason})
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
	st := &stream{id: t.next, c: c, open: make(chan struct{}), last: time.Now()}
	t.streams[st.id] = st
	t.mu.Unlock()
	if t.send(control{Open: st.id, Port: port}) != nil {
		t.drop(st, "", false)
		return
	}
	select {
	case <-st.open:
	case <-time.After(20 * time.Second):
		t.drop(st, "the session did not answer", true)
		return
	}
	st.mu.Lock()
	done := st.done
	st.mu.Unlock()
	if done {
		return
	}
	buf := make([]byte, 4+chunk)
	binary.BigEndian.PutUint32(buf, st.id)
	for {
		n, err := c.Read(buf[4:])
		if n > 0 {
			st.touch()
			if t.conn.Write(ws.Binary, buf[:4+n]) != nil {
				t.drop(st, "", false)
				return
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				// This side is done sending; the answer may still come.
				st.mu.Lock()
				done := st.done
				st.mu.Unlock()
				if !done {
					_ = t.send(control{End: st.id})
				}
				return
			}
			t.drop(st, "the connection here closed", true)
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
		t.drop(st, "", false)
	}
	_ = t.conn.Close()
	if t.OnPorts != nil {
		t.OnPorts(nil)
	}
}
