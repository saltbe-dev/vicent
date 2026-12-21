// Package tunneltest is the other end of the tunnel, as Brine's server
// keeps it: for Vicent's tests, and as a reading of the wire for whoever
// writes Brine's side (internal/tunnel says the wire).
package tunneltest

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"

	"github.com/saltbe-dev/vicent/internal/tunnel"
	"github.com/saltbe-dev/vicent/internal/ws"
)

// Peer is Brine's end: it says which ports the session has, and dials one
// for every stream Vicent opens.
type Peer struct {
	// Dial reaches a port in the session's container.
	Dial func(port int) (net.Conn, error)

	conn *ws.Conn
	mu   sync.Mutex
	// Listening is what Vicent last said about the ports.
	listening []tunnel.Port
	told      chan struct{}
	allowed   map[int]bool
	streams   map[uint32]net.Conn
	// Opened counts the streams Vicent asked for.
	opened int
	done   chan struct{}
}

// Open dials Vicent's tunnel address.
func Open(address string, header http.Header, dial func(port int) (net.Conn, error)) (*Peer, error) {
	c, err := ws.Dial(address, header)
	if err != nil {
		return nil, err
	}
	p := &Peer{Dial: dial, conn: c, told: make(chan struct{}, 16), allowed: map[int]bool{}, streams: map[uint32]net.Conn{}, done: make(chan struct{})}
	go p.serve()
	return p, nil
}

// Ports tells Vicent the session's ports and waits for what it says back.
func (p *Peer) Ports(ports ...int) []tunnel.Port {
	p.mu.Lock()
	p.allowed = map[int]bool{}
	for _, n := range ports {
		p.allowed[n] = true
	}
	p.mu.Unlock()
	if ports == nil {
		ports = []int{}
	}
	p.text(map[string]any{"ports": ports})
	select {
	case <-p.told:
	case <-p.done:
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]tunnel.Port{}, p.listening...)
}

// Streams is how many streams Vicent asked for so far.
func (p *Peer) Streams() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.opened
}

// Done is closed when the tunnel ended.
func (p *Peer) Done() <-chan struct{} { return p.done }

// Close ends the tunnel from Brine's side.
func (p *Peer) Close() { _ = p.conn.Close() }

func (p *Peer) text(v any) {
	b, _ := json.Marshal(v)
	_ = p.conn.Write(ws.Text, b)
}

func (p *Peer) serve() {
	defer func() {
		p.mu.Lock()
		for _, c := range p.streams {
			c.Close()
		}
		p.mu.Unlock()
		close(p.done)
	}()
	for {
		kind, data, err := p.conn.Read()
		if err != nil {
			return
		}
		if kind == ws.Binary {
			if len(data) < 4 {
				continue
			}
			p.mu.Lock()
			c := p.streams[binary.BigEndian.Uint32(data)]
			p.mu.Unlock()
			if c != nil {
				_, _ = c.Write(data[4:])
			}
			continue
		}
		var m struct {
			Listening []tunnel.Port `json:"listening"`
			Open      uint32        `json:"open"`
			Port      int           `json:"port"`
			End       uint32        `json:"end"`
			Close     uint32        `json:"close"`
		}
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch {
		case m.Listening != nil:
			p.mu.Lock()
			p.listening = m.Listening
			p.mu.Unlock()
			select {
			case p.told <- struct{}{}:
			default:
			}
		case m.Open != 0:
			go p.open(m.Open, m.Port)
		case m.End != 0:
			p.mu.Lock()
			c := p.streams[m.End]
			p.mu.Unlock()
			if tc, ok := c.(*net.TCPConn); ok {
				_ = tc.CloseWrite()
			}
		case m.Close != 0:
			p.mu.Lock()
			c := p.streams[m.Close]
			delete(p.streams, m.Close)
			p.mu.Unlock()
			if c != nil {
				c.Close()
			}
		}
	}
}

// open dials the port for a stream: a port of the list, and no other.
func (p *Peer) open(id uint32, port int) {
	p.mu.Lock()
	ok := p.allowed[port]
	p.opened++
	p.mu.Unlock()
	if !ok {
		p.text(map[string]any{"close": id, "reason": "not a port of this session"})
		return
	}
	c, err := p.Dial(port)
	if err != nil {
		p.text(map[string]any{"close": id, "reason": "nothing answers on this port in the session"})
		return
	}
	p.mu.Lock()
	p.streams[id] = c
	p.mu.Unlock()
	p.text(map[string]any{"opened": id})
	buf := make([]byte, 4+32<<10)
	binary.BigEndian.PutUint32(buf, id)
	for {
		n, err := c.Read(buf[4:])
		if n > 0 {
			if p.conn.Write(ws.Binary, buf[:4+n]) != nil {
				return
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				p.text(map[string]any{"end": id})
			}
			p.text(map[string]any{"close": id})
			p.mu.Lock()
			delete(p.streams, id)
			p.mu.Unlock()
			c.Close()
			return
		}
	}
}
