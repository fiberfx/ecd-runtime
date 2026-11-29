package valkey

import (
	"bytes"
	"net"
	"sync"
	"sync/atomic"
	"testing"
)

// execToken is how the name of EXEC reaches the server in RESP: a bulk string of four bytes.
var execToken = []byte("$4\r\nEXEC\r\n")

// proxy is a TCP proxy between a client and a server for the tests. It forwards both directions, counts the
// connections it accepts and the EXECs it forwards to the server, and can swallow the server's replies (drop) or close
// its links (cut), so that a test sees a pipeline whose replies never come or a connection that breaks.
type proxy struct {
	addr   string
	ln     net.Listener
	target string

	mu      sync.Mutex
	links   []*link
	accepts int
	execs   int
}

// link is one proxied connection: the client's side and the server's.
type link struct {
	client net.Conn
	server net.Conn
	drop   atomic.Bool
}

// newProxy starts a proxy to target on a free port of 127.0.0.1, closed when the test ends.
func newProxy(t *testing.T, target string) *proxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &proxy{addr: ln.Addr().String(), ln: ln, target: target}
	go p.serve()
	t.Cleanup(p.close)
	return p
}

// serve accepts connections and links each to a new connection to the target.
func (p *proxy) serve() {
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		s, err := net.Dial("tcp", p.target)
		if err != nil {
			c.Close()
			continue
		}
		l := &link{client: c, server: s}
		p.mu.Lock()
		p.accepts++
		p.links = append(p.links, l)
		p.mu.Unlock()
		go p.up(l)
		go p.down(l)
	}
}

// up copies the client's bytes to the server and counts the EXECs among them, across reads.
func (p *proxy) up(l *link) {
	defer l.close()
	buf := make([]byte, 32<<10)
	var tail []byte
	for {
		n, err := l.client.Read(buf)
		if n > 0 {
			// tail is shorter than execToken, so a token is counted once, in the read that ends it.
			seen := append(tail, buf[:n]...)
			p.mu.Lock()
			p.execs += bytes.Count(seen, execToken)
			p.mu.Unlock()
			tail = append([]byte(nil), seen[max(0, len(seen)-len(execToken)+1):]...)
			if _, err := l.server.Write(buf[:n]); err != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// down copies the server's bytes to the client, and swallows them once the link drops.
func (p *proxy) down(l *link) {
	defer l.close()
	buf := make([]byte, 32<<10)
	for {
		n, err := l.server.Read(buf)
		if n > 0 && !l.drop.Load() {
			if _, err := l.client.Write(buf[:n]); err != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// close closes both sides of the link.
func (l *link) close() {
	l.client.Close()
	l.server.Close()
}

// drop makes every link open now swallow the server's replies from here on; a link accepted later forwards them.
func (p *proxy) drop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, l := range p.links {
		l.drop.Store(true)
	}
}

// cut closes every link open now.
func (p *proxy) cut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, l := range p.links {
		l.close()
	}
}

// counts returns the connections the proxy accepted and the EXECs it forwarded so far.
func (p *proxy) counts() (accepts, execs int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.accepts, p.execs
}

// close stops the proxy and closes its links.
func (p *proxy) close() {
	p.ln.Close()
	p.cut()
}
