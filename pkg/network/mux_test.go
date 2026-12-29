package network

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/nspcc-dev/neo-go/internal/fakechain"
	"github.com/nspcc-dev/neo-go/pkg/config"
	"github.com/nspcc-dev/neo-go/pkg/config/netmode"
	nio "github.com/nspcc-dev/neo-go/pkg/io"
	"github.com/nspcc-dev/neo-go/pkg/network/payload"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
)

func newTestMux(t *testing.T, addrs ...config.AnnounceableAddress) *Mux {
	if len(addrs) == 0 {
		addrs = []config.AnnounceableAddress{{Address: "127.0.0.1:0"}}
	}
	m, err := NewMux(addrs, zaptest.NewLogger(t))
	require.NoError(t, err)
	t.Cleanup(m.Close)
	return m
}

// newMuxTestServer creates a Server with real TCP transport, it uses the given
// Mux or its own listener if there is no Mux.
func newMuxTestServer(t *testing.T, magic netmode.Magic, m *Mux) (*Server, error) {
	cfg := ServerConfig{
		Net:               magic,
		Mux:               m,
		UserAgent:         "/test/",
		AttemptConnPeers:  1, // Don't request addresses from peers, an empty reply leads to disconnect.
		ProtoTickInterval: time.Second,
		PingInterval:      time.Second,
		PingTimeout:       time.Second,
	}
	if m == nil {
		cfg.Addresses = []config.AnnounceableAddress{{Address: "127.0.0.1:0"}}
	}
	return NewServer(cfg, fakechain.NewFakeChain(), new(fakechain.FakeStateSync), zaptest.NewLogger(t))
}

func startMuxTestServer(t *testing.T, magic netmode.Magic, m *Mux) *Server {
	s, err := newMuxTestServer(t, magic, m)
	require.NoError(t, err)
	startWithCleanup(t, s)
	if m != nil {
		require.Eventually(t, func() bool { return m.has(magic) }, 5*time.Second, time.Millisecond)
	} else {
		require.Eventually(t, func() bool {
			_, port := s.transports[0].HostPort()
			return port != "0"
		}, 5*time.Second, time.Millisecond)
	}
	return s
}

func dialTest(t *testing.T, s *Server, addr string) {
	_, err := s.transports[0].Dial(addr, 5*time.Second)
	require.NoError(t, err)
}

func requirePeers(t *testing.T, s *Server, n int) {
	require.Eventually(t, func() bool { return s.PeerCount() == n && s.HandshakedPeersCount() == n },
		5*time.Second, 5*time.Millisecond)
}

// requireClosed checks that the remote side closes the connection in less than d.
func requireClosed(t *testing.T, c net.Conn, d time.Duration) {
	require.NoError(t, c.SetReadDeadline(time.Now().Add(d)))
	var err error
	for b := make([]byte, 1024); err == nil; {
		_, err = c.Read(b)
	}
	var netErr net.Error
	require.False(t, errors.As(err, &netErr) && netErr.Timeout(), "connection is not closed")
}

func TestMux(t *testing.T) {
	const n = 5
	var (
		m1, m2 = newTestMux(t), newTestMux(t)
		addr   = m1.addresses()[0].Address
		s1, s2 []*Server
	)
	for i := range netmode.Magic(n) {
		s1 = append(s1, startMuxTestServer(t, 100+i, m1))
		s2 = append(s2, startMuxTestServer(t, 100+i, m2))
		dialTest(t, s2[i], addr)
	}
	for i := range n {
		requirePeers(t, s1[i], 1)
		requirePeers(t, s2[i], 1)
	}

	t.Run("regular server", func(t *testing.T) {
		s := startMuxTestServer(t, 100, nil)
		dialTest(t, s, addr) // Regular to Mux.
		requirePeers(t, s, 1)
		requirePeers(t, s1[0], 2)

		_, port := s.transports[0].HostPort()
		dialTest(t, s2[0], net.JoinHostPort("127.0.0.1", port)) // Mux to regular.
		requirePeers(t, s, 2)
	})

	t.Run("duplicating network", func(t *testing.T) {
		_, err := newMuxTestServer(t, 101, m1)
		require.ErrorContains(t, err, "already served")
	})

	t.Run("restart", func(t *testing.T) {
		s1[1].Shutdown()
		require.False(t, m1.has(101))
		requirePeers(t, s2[1], 0)
		requirePeers(t, s1[2], 1) // Others are not affected.

		s := startMuxTestServer(t, 101, m1)
		dialTest(t, s2[1], addr)
		requirePeers(t, s, 1)
		requirePeers(t, s2[1], 1)
	})
}

func TestMuxBadConnections(t *testing.T) {
	m := newTestMux(t)
	startMuxTestServer(t, 100, m)
	dial := func(t *testing.T) net.Conn {
		c, err := net.Dial("tcp", m.addresses()[0].Address)
		require.NoError(t, err)
		t.Cleanup(func() { c.Close() })
		return c
	}

	unknown, err := NewMessage(CMDVersion, payload.NewVersion(999, 1, "/test/", nil)).Bytes()
	require.NoError(t, err)
	for name, data := range map[string][]byte{
		"unknown network":    unknown,
		"not a version":      {byte(None), byte(CMDVerack), 0},
		"compressed version": {byte(Compressed), byte(CMDVersion), 4, 100, 0, 0, 0},
		"garbage":            []byte("GET / HTTP/1.1\r\n\r\n"),
	} {
		t.Run(name, func(t *testing.T) {
			c := dial(t)
			_, err := c.Write(data)
			require.NoError(t, err)
			requireClosed(t, c, muxVersionTimeout/2)
		})
	}

	t.Run("silent", func(t *testing.T) {
		requireClosed(t, dial(t), 2*muxVersionTimeout)
	})

	t.Run("fragmented version", func(t *testing.T) {
		b, err := NewMessage(CMDVersion, payload.NewVersion(100, 1, "/test/", nil)).Bytes()
		require.NoError(t, err)
		c := dial(t)
		for i := range b {
			_, err = c.Write(b[i : i+1])
			require.NoError(t, err)
			time.Sleep(time.Millisecond)
		}
		require.NoError(t, c.SetReadDeadline(time.Now().Add(5*time.Second)))
		r := nio.NewBinReaderFromIO(c)
		for _, cmd := range []CommandType{CMDVersion, CMDVerack} {
			msg := new(Message)
			require.NoError(t, msg.Decode(r))
			require.Equal(t, cmd, msg.Command)
		}
	})

	t.Run("close with pending connection", func(t *testing.T) {
		c := dial(t)
		require.Eventually(t, func() bool {
			l := m.listeners[0]
			l.lock.Lock()
			defer l.lock.Unlock()
			return len(l.pending) == 1
		}, 5*time.Second, time.Millisecond)
		start := time.Now()
		m.Close()
		require.Less(t, time.Since(start), muxVersionTimeout/2)
		requireClosed(t, c, muxVersionTimeout/2)
	})
}

func TestMuxAddresses(t *testing.T) {
	m := newTestMux(t,
		config.AnnounceableAddress{Address: "127.0.0.1:0"},
		config.AnnounceableAddress{Address: "127.0.0.2:0", AnnouncedPort: 123},
	)
	s := startMuxTestServer(t, 100, m)

	first := m.listeners[0].listener.Addr().(*net.TCPAddr)
	port, err := s.Port(first)
	require.NoError(t, err)
	require.Equal(t, uint16(first.Port), port)
	port, err = s.Port(m.listeners[1].listener.Addr())
	require.NoError(t, err)
	require.Equal(t, uint16(123), port)

	require.Eventually(t, func() bool { return m.listeners[1].server(100) == s }, 5*time.Second, time.Millisecond)
	for i, a := range m.addresses() {
		dialTest(t, startMuxTestServer(t, 100, nil), a.Address)
		requirePeers(t, s, i+1)
	}

	_, err = NewMux(nil, zaptest.NewLogger(t))
	require.Error(t, err)
	_, err = NewMux([]config.AnnounceableAddress{{Address: "127.0.0.1:0"}, {Address: first.String()}}, zaptest.NewLogger(t))
	require.ErrorContains(t, err, "failed to listen")
}

// Connection can be routed to the Server that is being stopped, it must not hang.
func TestTCPPeerServerShutdown(t *testing.T) {
	s := startMuxTestServer(t, 100, newTestMux(t))
	s.Shutdown()

	local, remote := net.Pipe()
	defer remote.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		p := NewTCPPeer(local, "", s)
		p.handleConn()
		p.Disconnect(errServerShutdown)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("peer is stuck")
	}
	_, err := remote.Read(make([]byte, 1))
	require.ErrorIs(t, err, io.EOF)
}
