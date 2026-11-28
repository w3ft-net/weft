package transport

import (
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func useNetwork(t *testing.T) *Network {
	t.Helper()
	n := NewNetwork()
	UseNetwork(n)
	t.Cleanup(func() { UseNetwork(nil) })
	return n
}

func serveIn(t *testing.T, n *Network, addr string) *grpc.Server {
	t.Helper()
	lis, err := n.Listen(addr)
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	healthpb.RegisterHealthServer(srv, health.NewServer())
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)
	return srv
}

// A client dials a server by name, through the process's DialOption as the
// real ones do, with no socket and no DNS.
func TestNetwork_AClientReachesAServerByPort(t *testing.T) {
	n := useNetwork(t)
	serveIn(t, n, "coordinator:9025")
	if err := check("coordinator:9025"); err != nil {
		t.Fatal(err)
	}
}

func TestNetwork_ANameNothingListensOnFailsToConnect(t *testing.T) {
	useNetwork(t)
	if err := check("nobody:1"); err == nil {
		t.Fatal("a call to a name nothing listens on succeeded")
	}
}

func TestNetwork_AClosedListenerFreesItsName(t *testing.T) {
	n := useNetwork(t)
	lis, err := n.Listen("shard-1:9030")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.Listen("shard-1:9030"); err == nil {
		t.Error("two listeners held one name")
	}
	lis.Close()
	if _, err := n.Listen("shard-1:9030"); err != nil {
		t.Errorf("a name was not freed by closing its listener: %v", err)
	}
}
