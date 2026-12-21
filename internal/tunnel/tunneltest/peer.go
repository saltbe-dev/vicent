// Package tunneltest is the other end of the tunnel, as Brine's server
// keeps it: for Vicent's tests, and as a reading of the wire for whoever
// writes Brine's side (internal/tunnel says the wire).
package tunneltest

import (
	"encoding/binary"
	"encoding/json"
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
	streams   map[uint32]chan []byte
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
	p := &Peer{Dial: dial, conn: c, told: make(chan struct{}, 16), allowed: map[int]bool{}, streams: map[uint32]chan []byte{}, done: make(chan struct{})}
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
		for id, in := range p.streams {
			delete(p.streams, id)
			close(in)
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
			if len(data) < 5 {
				continue
			}
			id := binary.BigEndian.Uint32(data[1:])
			p.mu.Lock()
			in := p.streams[id]
			p.mu.Unlock()
			switch data[0] {
			case tunnel.KindOpen:
				p.mu.Lock()
				p.opened++
				ok := in == nil && len(data) == 7 && len(p.streams) < tunnel.MaxStreams && p.allowed[int(binary.BigEndian.Uint16(data[5:]))]
				if ok {
					in = make(chan []byte, 1024)
					p.streams[id] = in
				}
				p.mu.Unlock()
				if !ok {
					p.close(id) // refused: closed at once
					continue
				}
				go p.carry(id, int(binary.BigEndian.Uint16(data[5:])), in)
			case tunnel.KindData:
				if in != nil {
					select {
					case in <- data[5:]:
					default: // a test's peer: it does not hold more than this
					}
				}
			case tunnel.KindClose:
				if in != nil {
					p.mu.Lock()
					delete(p.streams, id)
					p.mu.Unlock()
					close(in)
				}
			}
			continue
		}
		var m struct {
			Listening []tunnel.Port `json:"listening"`
		}
		if json.Unmarshal(data, &m) == nil && m.Listening != nil {
			p.mu.Lock()
			p.listening = m.Listening
			p.mu.Unlock()
			select {
			case p.told <- struct{}{}:
			default:
			}
		}
	}
}

func (p *Peer) close(id uint32) {
	var b [5]byte
	tunnel.Frame(b[:], tunnel.KindClose, id)
	_ = p.conn.Write(ws.Binary, b[:])
}

// carry dials the port for a stream (a port of the list, and no other) and
// passes what comes, both ways. What Vicent sent while it dialed waits in in.
func (p *Peer) carry(id uint32, port int, in chan []byte) {
	gone := func() bool { // Vicent closed it, or the tunnel ended
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.streams[id] != in {
			return true
		}
		delete(p.streams, id)
		return false
	}
	c, err := p.Dial(port)
	if err != nil {
		if !gone() {
			p.close(id)
		}
		return
	}
	defer c.Close()
	go func() {
		for b := range in {
			if _, err := c.Write(b); err != nil {
				break
			}
		}
		c.Close() // Vicent closed the stream
	}()
	buf := make([]byte, 5+32<<10)
	tunnel.Frame(buf, tunnel.KindData, id)
	for {
		n, err := c.Read(buf[5:])
		if n > 0 && p.conn.Write(ws.Binary, buf[:5+n]) != nil {
			return
		}
		if err != nil {
			if !gone() {
				p.close(id)
			}
			return
		}
	}
}
