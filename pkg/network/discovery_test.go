package network

import (
	"errors"
	"net"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nspcc-dev/neo-go/pkg/network/capability"
	"github.com/nspcc-dev/neo-go/pkg/network/payload"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeTransp struct {
	retFalse atomic.Int32
	started  atomic.Bool
	closed   atomic.Bool
	dialCh   chan string
	host     string
	port     string
}

type fakeAPeer struct {
	addr    string
	peer    string
	version *payload.Version
}

func (f *fakeAPeer) ConnectionAddr() string {
	return f.addr
}

func (f *fakeAPeer) PeerAddr() net.Addr {
	tcpAddr, err := net.ResolveTCPAddr("tcp", f.peer)
	if err != nil {
		panic(err)
	}
	return tcpAddr
}

func (f *fakeAPeer) RemoteAddr() net.Addr {
	connAddr, err := net.ResolveTCPAddr("tcp", f.addr)
	if err != nil {
		panic(err)
	}
	return connAddr
}

func (f *fakeAPeer) Version() *payload.Version {
	return f.version
}

func newFakeTransp(s *Server, addr string) Transporter {
	tr := &fakeTransp{}
	h, p, err := net.SplitHostPort(addr)
	if err == nil {
		tr.host = h
		tr.port = p
	}
	return tr
}

func (ft *fakeTransp) Dial(addr string, timeout time.Duration) (AddressablePeer, error) {
	var ret error
	if ft.retFalse.Load() > 0 {
		ret = errors.New("smth bad happened")
	}
	ft.dialCh <- addr

	return &fakeAPeer{addr: addr, peer: addr}, ret
}
func (ft *fakeTransp) Accept() {
	if ft.started.Load() {
		panic("started twice")
	}
	ft.host = "0.0.0.0"
	ft.port = "42"
	ft.started.Store(true)
}
func (ft *fakeTransp) Proto() string {
	return ""
}
func (ft *fakeTransp) HostPort() (string, string) {
	return ft.host, ft.port
}
func (ft *fakeTransp) Close() {
	if ft.closed.Load() {
		panic("closed twice")
	}
	ft.closed.Store(true)
}
func TestDefaultDiscoverer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ts := &fakeTransp{}
		ts.dialCh = make(chan string)
		const dialTimeout = time.Second / 16
		d := NewDefaultDiscovery(nil, dialTimeout, ts)

		var set1 = []string{"1.1.1.1:10333", "2.2.2.2:10333"}
		slices.Sort(set1)

		// Added addresses should end up in the pool and in the unconnected set.
		// Done twice to check re-adding unconnected addresses, which should be
		// a no-op.
		for range 2 {
			d.BackFill(set1...)
			assert.Equal(t, len(set1), d.PoolCount())
			set1D := d.UnconnectedPeers()
			slices.Sort(set1D)
			assert.Equal(t, 0, len(d.GoodPeers()))
			assert.Equal(t, 0, len(d.BadPeers()))
			require.Equal(t, set1, set1D)
		}
		require.Equal(t, 2, d.GetFanOut())

		// Request should make goroutines dial our addresses draining the pool.
		d.RequestRemote(len(set1))
		dialled := make([]string, 0)
		for range set1 {
			dialled = append(dialled, <-ts.dialCh)
		}
		// Let the dialers register their connections.
		synctest.Wait()
		assert.Equal(t, 0, len(d.UnconnectedPeers()))
		slices.Sort(dialled)
		assert.Equal(t, 0, d.PoolCount())
		assert.Equal(t, 0, len(d.BadPeers()))
		assert.Equal(t, 0, len(d.GoodPeers()))
		require.Equal(t, set1, dialled)

		// Registered good addresses should end up in appropriate set.
		for _, addr := range set1 {
			d.RegisterGood(&fakeAPeer{
				addr: addr,
				peer: addr,
				version: &payload.Version{
					Capabilities: capability.Capabilities{{
						Type: capability.FullNode,
						Data: &capability.Node{StartHeight: 123},
					}},
				},
			})
		}
		gAddrWithCap := d.GoodPeers()
		gAddrs := make([]string, len(gAddrWithCap))
		for i, addr := range gAddrWithCap {
			require.Equal(t, capability.Capabilities{
				{
					Type: capability.FullNode,
					Data: &capability.Node{StartHeight: 123},
				},
			}, addr.Capabilities)
			gAddrs[i] = addr.Address
		}
		slices.Sort(gAddrs)
		assert.Equal(t, 0, d.PoolCount())
		assert.Equal(t, 0, len(d.UnconnectedPeers()))
		assert.Equal(t, 0, len(d.BadPeers()))
		require.Equal(t, set1, gAddrs)

		// Re-adding connected addresses should be no-op.
		d.BackFill(set1...)
		assert.Equal(t, 0, len(d.UnconnectedPeers()))
		assert.Equal(t, 0, len(d.BadPeers()))
		assert.Equal(t, len(set1), len(d.GoodPeers()))
		require.Equal(t, 0, d.PoolCount())

		// Unregistering connected should work.
		for _, addr := range set1 {
			d.UnregisterConnected(&fakeAPeer{addr: addr, peer: addr}, false)
		}
		assert.Equal(t, 2, len(d.UnconnectedPeers())) // They're re-added automatically.
		assert.Equal(t, 0, len(d.BadPeers()))
		assert.Equal(t, len(set1), len(d.GoodPeers()))
		require.Equal(t, 2, d.PoolCount())

		// Now make Dial() fail and wait to see addresses in the bad list.
		ts.retFalse.Store(1)
		assert.Equal(t, len(set1), d.PoolCount())
		set1D := d.UnconnectedPeers()
		slices.Sort(set1D)
		assert.Equal(t, 0, len(d.BadPeers()))
		require.Equal(t, set1, set1D)

		dialledBad := make([]string, 0)
		d.RequestRemote(len(set1))
		for range connRetries * len(set1) {
			dialledBad = append(dialledBad, <-ts.dialCh)
		}
		// Let the dialers register the last failures and sleep out their
		// post-failure delay, so every bubble goroutine can exit.
		time.Sleep(dialTimeout)
		synctest.Wait()
		assert.Equal(t, 0, d.PoolCount())
		slices.Sort(dialledBad)
		for i := range set1 {
			for j := range connRetries {
				assert.Equal(t, set1[i], dialledBad[i*connRetries+j])
			}
		}
		assert.Equal(t, len(set1), len(d.BadPeers()))
		assert.Equal(t, 0, len(d.GoodPeers()))
		assert.Equal(t, 0, len(d.UnconnectedPeers()))

		// Re-adding bad addresses is a no-op.
		d.BackFill(set1...)
		assert.Equal(t, 0, len(d.UnconnectedPeers()))
		assert.Equal(t, len(set1), len(d.BadPeers()))
		assert.Equal(t, 0, len(d.GoodPeers()))
		require.Equal(t, 0, d.PoolCount())
	})
}

func TestSeedDiscovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var seeds = []string{"1.1.1.1:10333", "2.2.2.2:10333"}
		ts := &fakeTransp{}
		// Buffered so a dialer records its attempt and returns even when the
		// test is not receiving yet; the retry count below is what asserts
		// that seeds keep trying.
		ts.dialCh = make(chan string, 8*connRetries*len(seeds))
		ts.retFalse.Store(1) // Fail all dial requests.
		slices.Sort(seeds)

		const dialTimeout = time.Second / 10
		d := NewDefaultDiscovery(seeds, dialTimeout, ts)

		d.RequestRemote(len(seeds))
		for range connRetries * 2 * len(seeds) {
			<-ts.dialCh
		}

		// Let the dialers succeed so they exit and the bubble can end. A
		// dialer that already read retFalse == 1 fails, waits out its
		// post-failure delay and is replaced by a goroutine that starts with
		// a sleep of up to tryMaxWait, so no dialer can be left asleep after
		// this wait; a goroutine still blocked then fails the bubble.
		ts.retFalse.Store(0)
		time.Sleep(dialTimeout + 2*tryMaxWait)
		synctest.Wait()
	})
}
