package family

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"sync"
)

// serverHello is the number whoever answered a connection gave it, in the first packet it sent.
//
// **It is what tells a server from a proxy that speaks for one.** ProxySQL and MaxScale number
// the sessions of their own clients, greet each with that number, and answer a KILL
// themselves, for the session of theirs that has the number in it. The process list they pass
// on is the server's, whose numbers are others, so a KILL of an id read there ends whichever
// client of the proxy happens to have it, and is answered as done. The server's own
// CONNECTION_ID() is the number of the greeting where nothing stands in between, a TCP
// forwarder included, and another one where something does.
//
// The driver reads the packet and keeps no number, so it is read on the way through.
type serverHello struct {
	mu    sync.Mutex
	head  []byte
	id    uint32
	known bool
	done  bool
}

// dial connects as the driver does by itself, and reads the greeting as it arrives. A
// connection made again is greeted again, and the last is the one in use: a call holds one.
func (g *serverHello) dial(ctx context.Context, network, address string) (net.Conn, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, network, address)
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.head, g.id, g.known, g.done = nil, 0, false, false
	return greetedConn{conn, g}, nil
}

// connectionID is the number, and whether there was one.
func (g *serverHello) connectionID() (uint32, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.id, g.known
}

// greetingRead bounds what is kept of a stranger that never ends the version it opened with.
const greetingRead = 512

// read takes the next bytes the server sent: a header of four bytes, the version of the
// protocol, that of the server up to a zero byte, and the number in four, the lowest first.
func (g *serverHello) read(p []byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.done {
		return
	}
	g.head = append(g.head, p[:min(len(p), greetingRead-len(g.head))]...)
	const version = 5
	if len(g.head) < version {
		return
	}
	if end := bytes.IndexByte(g.head[version:], 0); g.head[version-1] == 10 && end >= 0 {
		number := g.head[version+end+1:]
		if len(number) < 4 {
			g.done = len(g.head) == greetingRead
			return
		}
		g.id, g.known = binary.LittleEndian.Uint32(number), true
	} else if g.head[version-1] == 10 && len(g.head) < greetingRead {
		return
	}
	g.head, g.done = nil, true
}

type greetedConn struct {
	net.Conn
	of *serverHello
}

func (c greetedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.of.read(p[:n])
	}
	return n, err
}
