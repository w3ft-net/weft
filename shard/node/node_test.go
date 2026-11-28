package node

import (
	"context"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"

	pb "github.com/w3ft-net/weft/proto/weftpb"
	"github.com/w3ft-net/weft/shard"
	"github.com/w3ft-net/weft/transport"
)

// coordinator is a coordinator that only hears heartbeats.
type coordinator struct {
	pb.UnimplementedWeftCoordinatorServer
	mu    sync.Mutex
	beats []*pb.ShardHeartbeatRequest
}

func (c *coordinator) Heartbeat(_ context.Context, r *pb.ShardHeartbeatRequest) (*pb.HeartbeatResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.beats = append(c.beats, r)
	return &pb.HeartbeatResponse{}, nil
}

func (c *coordinator) heard() []*pb.ShardHeartbeatRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]*pb.ShardHeartbeatRequest(nil), c.beats...)
}

// A node serves on the network and tells the coordinator it is there, as the
// instance the launcher named, at the address it serves on.
func TestStart_HeartbeatsTheCoordinatorAsTheInstanceItWasLaunchedAs(t *testing.T) {
	network := transport.NewNetwork()
	transport.UseNetwork(network)
	t.Cleanup(func() { transport.UseNetwork(nil) })

	coord := &coordinator{}
	lis, err := transport.Listen("coordinator:9026")
	if err != nil {
		t.Fatal(err)
	}
	gs := grpc.NewServer()
	pb.RegisterWeftCoordinatorServer(gs, coord)
	go gs.Serve(lis)
	t.Cleanup(gs.Stop)

	n, err := Start(context.Background(), Config{
		Addr: "shard-1:9100", CoordAddr: "coordinator:9026", InstanceID: "shard-1",
		Secret: "secret", Driver: shard.DuckDBDriver(), Interval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Stop()

	deadline := time.Now().Add(5 * time.Second)
	for len(coord.heard()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the coordinator heard no heartbeat")
		}
		time.Sleep(20 * time.Millisecond)
	}
	b := coord.heard()[0]
	if b.InstanceId != "shard-1" || b.Addr != "shard-1:9100" || b.ShardId != "" {
		t.Errorf("heartbeat = instance %q addr %q shard %q, want shard-1 at shard-1:9100, unclaimed", b.InstanceId, b.Addr, b.ShardId)
	}
}
