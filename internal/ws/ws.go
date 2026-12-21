// Package ws is a small WebSocket (RFC 6455): whole messages, text or
// binary, over a connection taken from an HTTP server or dialed by a
// client. No extensions, no subprotocols. It is what the tunnel between a
// Brine session and Vicent runs on (internal/tunnel).
package ws

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Kinds of message.
const (
	Text   = 1
	Binary = 2
)

const (
	opContinue = 0
	opClose    = 8
	opPing     = 9
	opPong     = 10
)

// MaxMessage is the largest message read.
const MaxMessage = 1 << 20

const guid = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// Conn is one WebSocket. Read from one goroutine; Write from any.
type Conn struct {
	c      net.Conn
	r      *bufio.Reader
	client bool // a client masks what it writes

	wmu    sync.Mutex
	closed bool
}

func accept(key string) string {
	h := sha1.Sum([]byte(key + guid))
	return base64.StdEncoding.EncodeToString(h[:])
}

func has(h http.Header, name, token string) bool {
	for _, v := range h.Values(name) {
		for _, t := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(t), token) {
				return true
			}
		}
	}
	return false
}

// IsUpgrade reports whether a request asks for a WebSocket.
func IsUpgrade(r *http.Request) bool {
	return r.Method == http.MethodGet && has(r.Header, "Connection", "upgrade") && has(r.Header, "Upgrade", "websocket")
}

// Upgrade answers a request with the WebSocket handshake and takes the
// connection over. On an error it has answered already.
func Upgrade(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	key := r.Header.Get("Sec-WebSocket-Key")
	if !IsUpgrade(r) || key == "" || r.Header.Get("Sec-WebSocket-Version") != "13" {
		w.Header().Set("Sec-WebSocket-Version", "13")
		http.Error(w, "this address is a WebSocket", http.StatusUpgradeRequired)
		return nil, errors.New("not a WebSocket handshake")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "cannot take the connection over", http.StatusInternalServerError)
		return nil, errors.New("the connection cannot be taken over")
	}
	c, rw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	_ = c.SetDeadline(time.Time{})
	_, err = fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", accept(key))
	if err == nil {
		err = rw.Flush()
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return &Conn{c: c, r: rw.Reader}, nil
}

// Dial opens a WebSocket to a ws:// address, with headers of the caller's.
func Dial(address string, header http.Header) (*Conn, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "ws" && u.Scheme != "http" {
		return nil, errors.New("only ws:// is dialed")
	}
	c, err := net.DialTimeout("tcp", u.Host, 10*time.Second)
	if err != nil {
		return nil, err
	}
	kb := make([]byte, 16)
	_, _ = rand.Read(kb)
	key := base64.StdEncoding.EncodeToString(kb)
	req, _ := http.NewRequest(http.MethodGet, "http://"+u.Host+u.RequestURI(), nil)
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Sec-WebSocket-Key", key)
	req.Header.Set("Sec-WebSocket-Version", "13")
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	if err := req.Write(c); err != nil {
		c.Close()
		return nil, err
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		c.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols || resp.Header.Get("Sec-WebSocket-Accept") != accept(key) {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		resp.Body.Close()
		c.Close()
		return nil, &HandshakeError{Status: resp.StatusCode, Body: string(b)}
	}
	_ = c.SetDeadline(time.Time{})
	return &Conn{c: c, r: br, client: true}, nil
}

// HandshakeError is a server that answered something else than a WebSocket.
type HandshakeError struct {
	Status int
	Body   string
}

func (e *HandshakeError) Error() string {
	return fmt.Sprintf("no WebSocket: the server answered %d", e.Status)
}

// SetReadDeadline bounds the next reads.
func (c *Conn) SetReadDeadline(t time.Time) error { return c.c.SetReadDeadline(t) }

// Read returns the next whole message. Pings are answered and pongs passed
// over on the way. io.EOF: the other side closed.
func (c *Conn) Read() (kind int, data []byte, err error) {
	var msg []byte
	kind = 0
	for {
		var h [2]byte
		if _, err := io.ReadFull(c.r, h[:]); err != nil {
			return 0, nil, err
		}
		fin, op := h[0]&0x80 != 0, int(h[0]&0x0f)
		if h[0]&0x70 != 0 {
			return 0, nil, errors.New("websocket: an extension nobody agreed on")
		}
		masked := h[1]&0x80 != 0
		n := uint64(h[1] & 0x7f)
		switch n {
		case 126:
			var b [2]byte
			if _, err := io.ReadFull(c.r, b[:]); err != nil {
				return 0, nil, err
			}
			n = uint64(binary.BigEndian.Uint16(b[:]))
		case 127:
			var b [8]byte
			if _, err := io.ReadFull(c.r, b[:]); err != nil {
				return 0, nil, err
			}
			n = binary.BigEndian.Uint64(b[:])
		}
		if n > MaxMessage || uint64(len(msg))+n > MaxMessage || (op >= 8 && (n > 125 || !fin)) {
			return 0, nil, errors.New("websocket: a message too large")
		}
		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(c.r, mask[:]); err != nil {
				return 0, nil, err
			}
		}
		p := make([]byte, n)
		if _, err := io.ReadFull(c.r, p); err != nil {
			return 0, nil, err
		}
		if masked {
			for i := range p {
				p[i] ^= mask[i&3]
			}
		}
		switch op {
		case opPing:
			if err := c.write(opPong, p); err != nil {
				return 0, nil, err
			}
			continue
		case opPong:
			continue
		case opClose:
			_ = c.write(opClose, p)
			return 0, nil, io.EOF
		case Text, Binary:
			if kind != 0 {
				return 0, nil, errors.New("websocket: a message inside another")
			}
			kind = op
		case opContinue:
			if kind == 0 {
				return 0, nil, errors.New("websocket: the rest of no message")
			}
		default:
			return 0, nil, errors.New("websocket: an unknown kind of frame")
		}
		msg = append(msg, p...)
		if fin {
			return kind, msg, nil
		}
	}
}

// Write sends one message.
func (c *Conn) Write(kind int, data []byte) error { return c.write(kind, data) }

// Ping asks the other side for a sign of life (its pong is read by Read).
func (c *Conn) Ping() error { return c.write(opPing, nil) }

func (c *Conn) write(op int, data []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.closed {
		return net.ErrClosed
	}
	head := make([]byte, 0, 14)
	head = append(head, 0x80|byte(op))
	mask := byte(0)
	if c.client {
		mask = 0x80
	}
	switch n := len(data); {
	case n < 126:
		head = append(head, mask|byte(n))
	case n < 1<<16:
		head = append(head, mask|126, byte(n>>8), byte(n))
	default:
		head = append(head, mask|127)
		head = binary.BigEndian.AppendUint64(head, uint64(n))
	}
	body := data
	if c.client {
		var key [4]byte
		_, _ = rand.Read(key[:])
		head = append(head, key[:]...)
		body = make([]byte, len(data))
		for i := range data {
			body[i] = data[i] ^ key[i&3]
		}
	}
	_ = c.c.SetWriteDeadline(time.Now().Add(30 * time.Second))
	if _, err := c.c.Write(append(head, body...)); err != nil {
		return err
	}
	return nil
}

// Close says goodbye (1000: done, as meant) and closes the connection.
func (c *Conn) Close() error { return c.CloseWith(1000) }

// CloseWith says goodbye with a code of RFC 6455, section 7.4.
func (c *Conn) CloseWith(code uint16) error {
	_ = c.write(opClose, []byte{byte(code >> 8), byte(code)})
	c.wmu.Lock()
	c.closed = true
	c.wmu.Unlock()
	return c.c.Close()
}
