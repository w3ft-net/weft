package transport

import (
	"context"
	"fmt"
	"net"
	"sync"
	"sync/atomic"

	"google.golang.org/grpc/resolver"
	"google.golang.org/grpc/test/bufconn"
)

// Network is a network inside one process: servers listen on ports, clients dial
// them, and no socket is opened. It lets the api, coordinator, compute and
// shards run as one program, where there is no network to listen on (a browser).
// Every address is on the one host, so only the port tells them apart: a server
// listening on ":9010" is reached by a client dialing "compute:9010".
type Network struct {
	mu        sync.Mutex
	listeners map[string]*bufconn.Listener
}

// bufferBytes is each direction's buffer of a connection.
const bufferBytes = 1 << 20

// NewNetwork is an empty network.
func NewNetwork() *Network { return &Network{listeners: map[string]*bufconn.Listener{}} }

// port is the port of addr, the key of a listener.
func port(addr string) (string, error) {
	_, p, err := net.SplitHostPort(addr)
	if err != nil || p == "" {
		return "", fmt.Errorf("in-process network: %q is not a host:port", addr)
	}
	return p, nil
}

// Listen serves addr. A port another listener holds is an error.
func (n *Network) Listen(addr string) (net.Listener, error) {
	p, err := port(addr)
	if err != nil {
		return nil, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if _, taken := n.listeners[p]; taken {
		return nil, fmt.Errorf("in-process network: port %s is already listened on", p)
	}
	l := bufconn.Listen(bufferBytes)
	n.listeners[p] = l
	return &listener{Listener: l, addr: addr, port: p, net: n}, nil
}

// Dial connects to the listener on addr's port.
func (n *Network) Dial(ctx context.Context, addr string) (net.Conn, error) {
	p, err := port(addr)
	if err != nil {
		return nil, err
	}
	n.mu.Lock()
	l := n.listeners[p]
	n.mu.Unlock()
	if l == nil {
		return nil, fmt.Errorf("in-process network: nothing listens on %s", addr)
	}
	return l.DialContext(ctx)
}

// listener frees its port when closed, so a shard that restarts can listen
// where it did before.
type listener struct {
	*bufconn.Listener
	addr, port string
	net        *Network
}

func (l *listener) Close() error {
	l.net.mu.Lock()
	if l.net.listeners[l.port] == l.Listener {
		delete(l.net.listeners, l.port)
	}
	l.net.mu.Unlock()
	return l.Listener.Close()
}

func (l *listener) Addr() net.Addr { return addr(l.addr) }

type addr string

func (addr) Network() string  { return "inproc" }
func (a addr) String() string { return string(a) }

var inProcess atomic.Pointer[Network]

// UseNetwork makes n the network of this process: Listen serves on it, and
// NewClient reaches the listeners on it, and no others. A process that never
// calls it listens and dials as it always did.
func UseNetwork(n *Network) { inProcess.Store(n) }

// Listen is net.Listen for every listener a weft process serves gRPC on: a TCP
// listener on addr, or, in a process that runs on a Network, a listener there.
func Listen(addr string) (net.Listener, error) {
	if n := inProcess.Load(); n != nil {
		return n.Listen(addr)
	}
	return net.Listen("tcp", addr)
}

// asIs is the "dns" scheme, which grpc.NewClient gives a bare address, taking
// the target as the one address: a name on a Network has no DNS record.
type asIs struct{}

func (asIs) Scheme() string { return "dns" }

func (asIs) Build(t resolver.Target, cc resolver.ClientConn, _ resolver.BuildOptions) (resolver.Resolver, error) {
	err := cc.UpdateState(resolver.State{Addresses: []resolver.Address{{Addr: t.Endpoint()}}})
	return asIsResolver{}, err
}

type asIsResolver struct{}

func (asIsResolver) ResolveNow(resolver.ResolveNowOptions) {}
func (asIsResolver) Close()                                {}
