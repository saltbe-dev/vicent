package tunnel_test

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/saltbe-dev/vicent/internal/tunnel"
	"github.com/saltbe-dev/vicent/internal/tunnel/tunneltest"
	"github.com/saltbe-dev/vicent/internal/ws"
)

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// setup is Vicent's end behind an HTTP server, and Brine's end dialing
// "the session": the test's own listeners, by another port than the one
// both ends call it by.
func setup(t *testing.T, session map[int]net.Listener) (*tunneltest.Peer, *tunnel.Tunnel) {
	t.Helper()
	got := make(chan *tunnel.Tunnel, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := ws.Upgrade(w, r)
		if err != nil {
			return
		}
		tn := tunnel.New(c)
		tn.Skip = func(p int) string {
			if p == 7633 {
				return "Vicent's own port"
			}
			return ""
		}
		got <- tn
		_ = tn.Serve()
	}))
	t.Cleanup(srv.Close)
	peer, err := tunneltest.Open("ws"+strings.TrimPrefix(srv.URL, "http"), nil, func(port int) (net.Conn, error) {
		l := session[port]
		if l == nil {
			return nil, fmt.Errorf("nothing on %d", port)
		}
		return net.Dial("tcp", l.Addr().String())
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(peer.Close)
	return peer, <-got
}

// echo is a server in "the session" that answers what it is sent, in capitals.
func echo(t *testing.T) net.Listener {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				// One line, answered: the wire has no way to say "no more to
				// send" and still take an answer, so nothing waits for that.
				b, _ := bufio.NewReaderSize(c, 1<<20).ReadString('\n')
				_, _ = c.Write([]byte(strings.ToUpper(strings.TrimSuffix(b, "\n"))))
			}()
		}
	}()
	return l
}

func ask(t *testing.T, port int, text string) (string, error) {
	t.Helper()
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 2*time.Second)
	if err != nil {
		return "", err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Write([]byte(text + "\n")); err != nil {
		return "", err
	}
	_ = c.(*net.TCPConn).CloseWrite()
	b, err := io.ReadAll(c)
	return string(b), err
}

func TestTunnel(t *testing.T) {
	api, db, busy := freePort(t), freePort(t), freePort(t)
	taken, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(busy))
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	peer, tn := setup(t, map[int]net.Listener{api: echo(t), db: echo(t)})

	said := peer.Ports(api, busy, 7633)
	want := map[int]bool{api: true, busy: false, 7633: false}
	if len(said) != 3 {
		t.Fatalf("listening: %+v", said)
	}
	for _, p := range said {
		if p.OK != want[p.Port] || (!p.OK && p.Reason == "") {
			t.Errorf("port %d: %+v", p.Port, p)
		}
	}
	// A connection here reaches the session's port, both ways, to its end.
	if got, err := ask(t, api, "hello"); err != nil || got != "HELLO" {
		t.Fatalf("through the tunnel: %q %v", got, err)
	}
	// Large, and many at once.
	big := strings.Repeat("abcdefghij", 60_000)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got, err := ask(t, api, big); err != nil || got != strings.ToUpper(big) {
				t.Errorf("a large stream: %d bytes back, %v", len(got), err)
			}
		}()
	}
	wg.Wait()
	// A port that is not on the list is not listened on.
	if _, err := ask(t, db, "x"); err == nil {
		t.Error("a port that was not on the list answered")
	}
	// The list changes: the new port opens, the old one closes.
	if said := peer.Ports(db); len(said) != 1 || !said[0].OK {
		t.Fatalf("the new list: %+v", said)
	}
	if got, _ := ask(t, db, "db"); got != "DB" {
		t.Errorf("the new port: %q", got)
	}
	if _, err := ask(t, api, "x"); err == nil {
		t.Error("a port taken off the list still answers")
	}
	// A port of the list with nothing behind it in the session: the
	// connection here is closed, not left hanging.
	nothing := freePort(t)
	peer.Ports(db, nothing)
	if got, err := ask(t, nothing, "x"); got != "" {
		t.Errorf("a port nobody answers in the session: %q %v", got, err)
	}
	// When the tunnel ends, nothing listens here any more.
	tn.Close()
	select {
	case <-peer.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Brine's end was not told")
	}
	if _, err := ask(t, db, "x"); err == nil {
		t.Error("a port still answers after the tunnel ended")
	}
	if len(tn.Ports()) != 0 {
		t.Errorf("ports after the end: %+v", tn.Ports())
	}
}

func TestTunnelLimits(t *testing.T) {
	api := freePort(t)
	hold, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	go func() {
		for {
			c, err := hold.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	peer, _ := setup(t, map[int]net.Listener{api: hold})
	peer.Ports(api)
	var conns []net.Conn
	defer func() {
		for _, c := range conns {
			c.Close()
		}
	}()
	for i := 0; i < tunnel.MaxStreams+10; i++ {
		c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(api))
		if err != nil {
			break
		}
		conns = append(conns, c)
	}
	time.Sleep(300 * time.Millisecond)
	if n := peer.Streams(); n > tunnel.MaxStreams {
		t.Errorf("%d streams were opened, more than the limit of %d", n, tunnel.MaxStreams)
	}
	// More ports than the limit: the rest are left out.
	many := make([]int, 0, tunnel.MaxPorts+5)
	for i := 0; i < tunnel.MaxPorts+5; i++ {
		many = append(many, freePort(t))
	}
	if said := peer.Ports(many...); len(said) > tunnel.MaxPorts {
		t.Errorf("%d ports listened on", len(said))
	}
}

func TestTunnelIdle(t *testing.T) {
	old, alive := tunnel.Idle, tunnel.Alive
	tunnel.Idle, tunnel.Alive = 200*time.Millisecond, 300*time.Millisecond
	defer func() { tunnel.Idle, tunnel.Alive = old, alive }()
	api := freePort(t)
	peer, _ := setup(t, map[int]net.Listener{api: echo(t)})
	peer.Ports(api)
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(api))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil || strings.Contains(err.Error(), "timeout") {
		t.Errorf("a silent stream was not closed: %v", err)
	}
}
