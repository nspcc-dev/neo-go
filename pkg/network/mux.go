package network

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/config/netmode"
	nio "github.com/nspcc-dev/neo-go/pkg/io"
	"go.uber.org/zap"
)

const (
	// muxVersionTimeout limits the time an inbound connection may take to send
	// the beginning of its Version message.
	muxVersionTimeout = 5 * time.Second
	// muxMaxPending is the maximum number of inbound connections per listener
	// that are not yet routed to any Server.
	muxMaxPending = 1024
	// muxAcceptRetryDelay is a pause made after a failed accept.
	muxAcceptRetryDelay = 50 * time.Millisecond
)

// Mux allows several Servers operating on different networks to share the same
// set of listening addresses. Every inbound connection is passed to the Server
// with the network magic specified in the Version message, which is the first
// one sent by any peer. Connections to unknown networks are dropped. The
// protocol is not changed, so peers don't need to know about Mux.
//
// Use [ServerConfig.Mux] to attach a Server. Servers start receiving
// connections on [Server.Start] and stop on [Server.Shutdown], both can be done
// at any moment of the Mux lifetime.
type Mux struct {
	listeners []*muxListener
	wg        sync.WaitGroup
}

// muxListener is a single listening address of Mux.
type muxListener struct {
	log       *zap.Logger
	listener  net.Listener
	announced uint16

	lock    sync.Mutex
	closed  bool
	servers map[netmode.Magic]*Server
	pending map[net.Conn]struct{}
}

// NewMux starts listening on all the given addresses and returns Mux ready to
// be used by Servers. It must be closed with [Mux.Close] when it's no longer
// needed.
func NewMux(addrs []config.AnnounceableAddress, log *zap.Logger) (*Mux, error) {
	if log == nil {
		return nil, errors.New("logger is a required parameter")
	}
	if len(addrs) == 0 {
		return nil, errors.New("no bind addresses configured")
	}
	m := new(Mux)
	for _, addr := range addrs {
		l, err := net.Listen("tcp", addr.Address)
		if err != nil {
			m.Close()
			return nil, fmt.Errorf("failed to listen on %s: %w", addr.Address, err)
		}
		ml := &muxListener{
			log:       log,
			listener:  l,
			announced: addr.AnnouncedPort,
			servers:   make(map[netmode.Magic]*Server),
			pending:   make(map[net.Conn]struct{}),
		}
		m.listeners = append(m.listeners, ml)
		m.wg.Go(ml.run)
	}
	return m, nil
}

// Close stops listening and drops connections that are not yet passed to any
// Server. Established peers are not affected, they're managed by Servers.
func (m *Mux) Close() {
	for _, l := range m.listeners {
		l.close()
	}
	m.wg.Wait()
}

// addresses returns actual addresses Mux is listening on.
func (m *Mux) addresses() []config.AnnounceableAddress {
	res := make([]config.AnnounceableAddress, 0, len(m.listeners))
	for _, l := range m.listeners {
		res = append(res, config.AnnounceableAddress{
			Address:       l.listener.Addr().String(),
			AnnouncedPort: l.announced,
		})
	}
	return res
}

// has checks whether there is an active Server with the given magic.
func (m *Mux) has(magic netmode.Magic) bool {
	for _, l := range m.listeners {
		if l.server(magic) != nil {
			return true
		}
	}
	return false
}

// transports returns transports for the given Server, one per each address in
// the same order as returned from addresses.
func (m *Mux) transports(s *Server) []Transporter {
	res := make([]Transporter, 0, len(m.listeners))
	for _, l := range m.listeners {
		res = append(res, &muxTransport{
			TCPTransport: NewTCPTransport(s, l.listener.Addr().String(), s.log),
			listener:     l,
		})
	}
	return res
}

func (l *muxListener) server(magic netmode.Magic) *Server {
	l.lock.Lock()
	defer l.lock.Unlock()
	return l.servers[magic]
}

func (l *muxListener) close() {
	l.lock.Lock()
	defer l.lock.Unlock()
	l.closed = true
	l.listener.Close()
	for c := range l.pending {
		c.Close()
	}
}

func (l *muxListener) run() {
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		conn, err := l.listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			l.log.Warn("TCP accept error", zap.Stringer("address", l.listener.Addr()), zap.Error(err))
			time.Sleep(muxAcceptRetryDelay)
			continue
		}
		if !l.addPending(conn) {
			conn.Close()
			continue
		}
		wg.Go(func() { l.route(conn) })
	}
}

func (l *muxListener) addPending(conn net.Conn) bool {
	l.lock.Lock()
	defer l.lock.Unlock()
	if l.closed || len(l.pending) >= muxMaxPending {
		return false
	}
	l.pending[conn] = struct{}{}
	return true
}

// route passes the connection to the appropriate Server or closes it.
func (l *muxListener) route(conn net.Conn) {
	magic, prefix, err := readVersionMagic(conn)

	l.lock.Lock()
	delete(l.pending, conn)
	s, closed := l.servers[magic], l.closed
	l.lock.Unlock()

	switch {
	case closed:
		err = net.ErrClosed
	case err == nil && s == nil:
		err = fmt.Errorf("%w: magic %d", errInvalidNetwork, magic)
	}
	if err != nil {
		l.log.Debug("inbound connection dropped",
			zap.Stringer("addr", conn.RemoteAddr()),
			zap.Error(err))
		conn.Close()
		return
	}
	p := NewTCPPeer(&prefixedConn{
		Conn: conn,
		r:    io.MultiReader(bytes.NewReader(prefix), conn),
	}, "", s)
	go p.handleConn()
}

// readVersionMagic reads the beginning of the Version message up to the network
// magic. It returns the magic and all the bytes read from the connection. The
// rest of the message is intentionally neither read nor checked, it's up to the
// Server.
func readVersionMagic(conn net.Conn) (netmode.Magic, []byte, error) {
	err := conn.SetReadDeadline(time.Now().Add(muxVersionTimeout))
	if err != nil {
		return 0, nil, err
	}
	var (
		prefix bytes.Buffer
		r      = nio.NewBinReaderFromIO(io.TeeReader(conn, &prefix))
		flags  = MessageFlag(r.ReadB())
		cmd    = CommandType(r.ReadB())
	)
	if r.Err != nil {
		return 0, nil, r.Err
	}
	// Version is never compressed, compression is negotiated by it.
	if cmd != CMDVersion || flags != None {
		return 0, nil, fmt.Errorf("unexpected first message: command %s, flags %d", cmd, flags)
	}
	_ = r.ReadVarUint() // Payload length.
	magic := netmode.Magic(r.ReadU32LE())
	if r.Err != nil {
		return 0, nil, r.Err
	}
	return magic, prefix.Bytes(), conn.SetReadDeadline(time.Time{})
}

// prefixedConn is a connection with some data already read from it.
type prefixedConn struct {
	net.Conn
	r io.Reader
}

// Read implements the [net.Conn] interface.
func (c *prefixedConn) Read(b []byte) (int, error) {
	return c.r.Read(b)
}

// muxTransport is a Transporter that accepts connections from the shared
// listener. Outgoing connections are the same as for TCPTransport.
type muxTransport struct {
	*TCPTransport
	listener *muxListener
	closed   bool // protected by listener's lock.
}

// Accept implements the Transporter interface. Unlike [TCPTransport.Accept] it
// doesn't block.
func (t *muxTransport) Accept() {
	l := t.listener
	l.lock.Lock()
	defer l.lock.Unlock()
	if t.closed {
		return
	}
	if s := l.servers[t.server.Net]; s != nil && s != t.server {
		t.log.Error("network is already served, inbound connections won't be accepted",
			zap.Stringer("address", l.listener.Addr()),
			zap.Uint32("magic", uint32(t.server.Net)))
		return
	}
	l.servers[t.server.Net] = t.server
}

// Close implements the Transporter interface. It doesn't affect other users of
// the same listener.
func (t *muxTransport) Close() {
	l := t.listener
	l.lock.Lock()
	defer l.lock.Unlock()
	t.closed = true
	if l.servers[t.server.Net] == t.server {
		delete(l.servers, t.server.Net)
	}
}
