// Package node is a shard process built from values, not flags and the
// environment: its gRPC server, its heartbeat to the coordinator, and Start,
// which runs both inside another program. cmd/shard/server is the same parts
// behind a main.
package node

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc"

	weftsdk "github.com/w3ft-net/weft-go"
	"github.com/w3ft-net/weft/backends/logs/live"
	weftcfg "github.com/w3ft-net/weft/config"
	"github.com/w3ft-net/weft/grpctoken"
	pb "github.com/w3ft-net/weft/proto/weftpb"
	"github.com/w3ft-net/weft/shard/heartbeat"
	shardsvc "github.com/w3ft-net/weft/shard/service"
	"github.com/w3ft-net/weft/transport"
)

// NewGRPCServer is srv's gRPC server, ready to Serve: every call must carry
// shardSecret, the token the coordinator and compute present.
func NewGRPCServer(srv *shardsvc.Server, shardSecret string, maxRecvBytes int) *grpc.Server {
	gs := grpc.NewServer(append(transport.ServerOptions(),
		grpc.MaxRecvMsgSize(maxRecvBytes),
		grpc.ChainUnaryInterceptor(weftsdk.GRPC.UnaryServerInterceptor(), grpctoken.SharedTokenUnaryServerInterceptor(shardSecret), srv.UnaryInterceptor()),
		grpc.ChainStreamInterceptor(weftsdk.GRPC.StreamServerInterceptor(), grpctoken.SharedTokenStreamServerInterceptor(shardSecret), srv.StreamInterceptor()),
	)...)
	pb.RegisterShardQueryServer(gs, srv)
	return gs
}

// Beat is what a shard's heartbeat tells the coordinator.
type Beat struct {
	// CoordAddr is the coordinator's gRPC address.
	CoordAddr string
	// Addr is where the shard's gRPC server is reached, and InstanceID the key
	// the coordinator matches a first heartbeat to the LAUNCHING shard it minted.
	Addr, InstanceID string
	// BinarySHA is the build's commit, empty on a local build.
	BinarySHA string
	Interval  time.Duration
	// Secret is the fleet secret an unconfigured shard presents.
	Secret string
}

// Heartbeat connects to the coordinator and sends a heartbeat now and every
// Interval, until ctx is cancelled. It carries the shard id srv has at each
// tick, so once the coordinator has christened the shard the beat names it
// instead of the empty id of an unclaimed one.
func Heartbeat(ctx context.Context, b Beat, srv *shardsvc.Server) {
	conn, err := transport.NewClient(b.CoordAddr)
	if err != nil {
		weftsdk.Infof(ctx, "heartbeat: connect to coordinator: %v", err)
		return
	}
	defer conn.Close()
	client := pb.NewWeftCoordinatorClient(conn)
	send := func() bool {
		return heartbeat.Send(client, b.Addr, b.InstanceID, b.BinarySHA, srv, b.Secret)
	}

	// Retry the first with backoff, to survive starting beside the coordinator.
	for i := 0; i < 10 && !send(); i++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(i+1) * time.Second):
		}
	}
	ticker := time.NewTicker(b.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			send()
		}
	}
}

// Config is a shard to run inside another program.
type Config struct {
	// Addr is the address its gRPC server listens on and the coordinator reaches
	// it at.
	Addr string
	// CoordAddr is the coordinator's gRPC address, for the heartbeat.
	CoordAddr string
	// InstanceID is what the shard tells the coordinator it is, which must be the
	// id the launcher stamped on the shard it launched.
	InstanceID string
	// Secret is the fleet secret (SHARD_SECRET).
	Secret string
	// Driver is the live store the shard keeps its logs in.
	Driver live.Driver
	// Interval is the heartbeat's; zero is ten seconds.
	Interval time.Duration
}

// Node is a running shard.
type Node struct {
	// Server is the shard's service, for what a program needs to read of it.
	Server *shardsvc.Server
	// Addr is where the shard serves.
	Addr   string
	gs     *grpc.Server
	cancel context.CancelFunc
	done   chan struct{}
}

// Start runs a blank shard: it serves on cfg.Addr and heartbeats until the
// coordinator christens it with Configure. The shard keeps no identity on disk,
// so a stopped one is gone. It runs until ctx is cancelled or Stop.
func Start(ctx context.Context, cfg Config) (*Node, error) {
	srv := shardsvc.NewBlankServer("", "", shardsvc.WithDriver(cfg.Driver))
	lis, err := transport.Listen(cfg.Addr)
	if err != nil {
		return nil, fmt.Errorf("shard %s: %w", cfg.InstanceID, err)
	}
	gs := NewGRPCServer(srv, cfg.Secret, weftcfg.Defaults().GRPCMaxRecvBytes)
	ctx, cancel := context.WithCancel(ctx)
	n := &Node{Server: srv, Addr: cfg.Addr, gs: gs, cancel: cancel, done: make(chan struct{})}
	interval := cfg.Interval
	if interval == 0 {
		interval = 10 * time.Second
	}
	go func() {
		defer close(n.done)
		go func() {
			if err := gs.Serve(lis); err != nil {
				weftsdk.Errorf(ctx, "shard %s: serve: %v", cfg.InstanceID, err)
			}
		}()
		Heartbeat(ctx, Beat{CoordAddr: cfg.CoordAddr, Addr: cfg.Addr, InstanceID: cfg.InstanceID, Interval: interval, Secret: cfg.Secret}, srv)
	}()
	return n, nil
}

// Stop stops the shard and waits for it to have.
func (n *Node) Stop() {
	n.cancel()
	n.gs.Stop()
	<-n.done
}
