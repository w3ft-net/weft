package inproc

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/w3ft-net/weft/backends/logs/live"
	"github.com/w3ft-net/weft/logdb"
	"github.com/w3ft-net/weft/shard/node"
)

// Launcher starts each shard as a node.Node on the process's network. The shard
// boots blank and heartbeats the coordinator, which christens it, as it does a
// shard on an instance.
type Launcher struct {
	// CoordAddr is the coordinator's address on the network, which the shards
	// heartbeat to.
	CoordAddr string
	// Secret is the fleet secret (SHARD_SECRET) the shards and the coordinator
	// share.
	Secret string
	// Driver is the live store every shard keeps its logs in.
	Driver live.Driver
	// HeartbeatInterval is the shards'; zero is ten seconds.
	HeartbeatInterval time.Duration
	// FirstPort is the port of the first shard, and each next one takes the next
	// port; zero is 9100.
	FirstPort int

	mu    sync.Mutex
	n     int
	nodes map[string]*node.Node
}

var (
	_ logdb.ShardLaunchAPI = (*Launcher)(nil)
	_ logdb.ShardLauncher  = (*Launcher)(nil)
)

// Platform is the launcher as a logdb platform, with windows too long for a shard
// to rotate while the page is open: the shards here keep no archive.
func (l *Launcher) Platform() logdb.Platform {
	cfg := logdb.DevProvisionerConfig()
	cfg.WindowDuration = 365 * 24 * time.Hour
	return logdb.Platform{Launcher: l, Config: cfg}
}

// local is the one availability zone: there is one process to stripe across.
const local = "local"

func (l *Launcher) AZsForTier(string) []string  { return []string{local} }
func (l *Launcher) StripeAZ(string, int) string { return local }

// Launch starts a shard and returns the instance id it will heartbeat as, which
// the shard FSM matches to the first heartbeat it hears.
func (l *Launcher) Launch(ctx context.Context, spec logdb.LaunchSpec) (logdb.LaunchResult, error) {
	id, _, err := l.start()
	if err != nil {
		return logdb.LaunchResult{}, fmt.Errorf("launch %s: %w", spec.ShardID, err)
	}
	return logdb.LaunchResult{InstanceID: id, AZ: local}, nil
}

// Terminate stops the shard launched as instanceID. One that is gone is stopped.
func (l *Launcher) Terminate(_ context.Context, instanceID string) error {
	if instanceID == "" {
		return errors.New("Terminate: instance id required")
	}
	l.mu.Lock()
	nd := l.nodes[instanceID]
	delete(l.nodes, instanceID)
	l.mu.Unlock()
	if nd != nil {
		nd.Stop()
	}
	return nil
}

// LaunchInstance and TerminateInstance are the older launcher interface a
// platform still names; the shard FSM uses Launch and Terminate.
func (l *Launcher) LaunchInstance(context.Context, string) (string, error) {
	_, addr, err := l.start()
	return addr, err
}

func (l *Launcher) TerminateInstance(ctx context.Context, id, addr string) error {
	if id == "" {
		l.mu.Lock()
		for k, nd := range l.nodes {
			if nd.Addr == addr {
				id = k
			}
		}
		l.mu.Unlock()
	}
	if id == "" {
		return nil
	}
	return l.Terminate(ctx, id)
}

// start runs the next shard and returns its instance id and address.
func (l *Launcher) start() (id, addr string, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	first := l.FirstPort
	if first == 0 {
		first = 9100
	}
	l.n++
	id = fmt.Sprintf("shard-%d", l.n)
	addr = fmt.Sprintf("%s:%d", id, first+l.n-1)
	nd, err := node.Start(context.Background(), node.Config{
		Addr: addr, CoordAddr: l.CoordAddr, InstanceID: id,
		Secret: l.Secret, Driver: l.Driver, Interval: l.HeartbeatInterval,
	})
	if err != nil {
		return "", "", err
	}
	if l.nodes == nil {
		l.nodes = map[string]*node.Node{}
	}
	l.nodes[id] = nd
	return id, addr, nil
}

// Close stops every shard the launcher started.
func (l *Launcher) Close() {
	l.mu.Lock()
	nodes := l.nodes
	l.nodes = nil
	l.mu.Unlock()
	for _, nd := range nodes {
		nd.Stop()
	}
}
