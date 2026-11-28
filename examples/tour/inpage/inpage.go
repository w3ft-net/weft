// Package inpage is the tour's whole stack as one program: the api, the
// coordinator, compute and a shard, on an in-process network, over in-memory
// stores. It opens no socket and touches no file, so it runs where there are
// neither: in a browser, built for js/wasm. The processes are the ones the
// tour's containers run, wired as their mains wire them; only what a main reads
// from flags, the environment and the disk is given here as values.
package inpage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"

	"github.com/graybeardcorp/warp/pkg/bash"
	weftapi "github.com/w3ft-net/weft/api"
	"github.com/w3ft-net/weft/backends/history/memrepo"
	"github.com/w3ft-net/weft/backends/logs/archive"
	"github.com/w3ft-net/weft/backends/logs/archive/parquet"
	"github.com/w3ft-net/weft/backends/logs/dialect"
	"github.com/w3ft-net/weft/backends/logs/live"
	"github.com/w3ft-net/weft/backends/mem"
	computesrv "github.com/w3ft-net/weft/cmd/compute/server"
	coordsrv "github.com/w3ft-net/weft/cmd/coordinator/server"
	"github.com/w3ft-net/weft/compute"
	"github.com/w3ft-net/weft/config"
	"github.com/w3ft-net/weft/coordinator"
	coordsvc "github.com/w3ft-net/weft/coordinator/service"
	"github.com/w3ft-net/weft/deployment"
	"github.com/w3ft-net/weft/examples/tour/assemble"
	"github.com/w3ft-net/weft/ext/launcher/inproc"
	"github.com/w3ft-net/weft/grpckeepalive"
	"github.com/w3ft-net/weft/identity"
	"github.com/w3ft-net/weft/identity/open"
	"github.com/w3ft-net/weft/logdb"
	"github.com/w3ft-net/weft/mounts"
	"github.com/w3ft-net/weft/planner"
	pb "github.com/w3ft-net/weft/proto/weftpb"
	"github.com/w3ft-net/weft/shape"
	"github.com/w3ft-net/weft/transport"
	"github.com/w3ft-net/weft/witrepo"

	weftsdk "github.com/w3ft-net/weft-go"
)

// The addresses of the stack's servers on its network. Only the port tells them
// apart.
const (
	computeAddr  = "compute:9010"
	coordAddr    = "coordinator:9025"
	internalAddr = "coordinator:9026"
	shardSecret  = "tour-shard-secret"
	holder       = "inpage"
)

// Config is what the stack runs on.
type Config struct {
	// Driver is the live store the shard keeps its logs in. It also says which
	// SQL the planner writes, so it is the dialect of both tiers.
	Driver live.Driver
	// Routes adds a deployment's own routes to the api, as an api extension's do. It
	// is given the stores the stack keeps.
	Routes func(*mem.Stores) func(*weftapi.Routes)
	// HeartbeatInterval is the shard's; zero is the launcher's.
	HeartbeatInterval time.Duration
}

// Stack is a running stack.
type Stack struct {
	// Handler is the api: what the shell's requests go to.
	Handler http.Handler
	// Stores are the stores it keeps, for a program that seeds them.
	Stores *mem.Stores
	// History is where saves to tracked files are recorded, which `git` reads.
	History *memrepo.Store
	// Coord is the coordinator, for a program that feeds it rows.
	Coord *coordinator.Coordinator

	stops []func()
}

// Close stops the stack, newest part first, and frees the network.
func (s *Stack) Close() {
	for i := len(s.stops) - 1; i >= 0; i-- {
		s.stops[i]()
	}
}

// Start runs the stack until ctx is cancelled or Close.
func Start(ctx context.Context, cfg Config) (*Stack, error) {
	if cfg.Driver == nil {
		return nil, errors.New("inpage: no live store")
	}
	s := &Stack{Stores: mem.Open(), History: memrepo.New()}
	ctx, cancel := context.WithCancel(ctx)
	s.stops = append(s.stops, cancel)
	if err := s.start(ctx, cfg); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Stack) start(ctx context.Context, cfg Config) error {
	network := transport.NewNetwork()
	transport.UseNetwork(network)
	s.stops = append(s.stops, func() { transport.UseNetwork(nil) })

	d := cfg.Driver.Dialect()
	if err := registerDialect(d); err != nil {
		return err
	}
	st := s.Stores
	dep := assemble.Deployment(assemble.Stores{
		Sources: st.Sources, Crons: st.Crons, Bins: st.Bins, Tokens: st.Tokens,
		Dashboards: st.Dashboards, Tmp: st.Tmp, Ingest: st.Ingest, Notify: st.Notify,
	}, s.History)
	dep.Dialects = planner.Dialects{Live: d, Archive: d}
	planner.SetDialects(dep.Dialects)

	if err := s.startCompute(d); err != nil {
		return err
	}
	if err := s.startCoordinator(ctx, cfg, dep); err != nil {
		return err
	}
	return s.startAPI(ctx, cfg, dep)
}

// registerDialect makes d one a deployment's configuration can name, unless it is.
func registerDialect(d dialect.Dialect) error {
	if _, err := dialect.Lookup(d.Name()); err == nil {
		return nil
	}
	return dialect.Register(d)
}

// serve runs srv on addr until the stack closes.
func (s *Stack) serve(srv *grpc.Server, addr string) error {
	lis, err := transport.Listen(addr)
	if err != nil {
		return err
	}
	go srv.Serve(lis)
	s.stops = append(s.stops, srv.Stop)
	return nil
}

func (s *Stack) startCompute(d dialect.Dialect) error {
	reader := noArchive{d}
	archives, err := compute.NewArchiveRouter(map[string]string{archive.Default: "none"}, map[string]archive.Reader{"none": reader})
	if err != nil {
		return fmt.Errorf("compute: archive readers: %w", err)
	}
	return s.serve(computesrv.NewServer(archives, shardSecret), computeAddr)
}

// noArchive reads every format and opens none: a stack with no archive has no
// archived shard to read, and one that asked would be told so.
type noArchive struct{ d dialect.Dialect }

func (r noArchive) Dialect() dialect.Dialect { return r.d }

func (noArchive) Reads() []string {
	var ids []string
	for _, f := range parquet.Formats() {
		ids = append(ids, f.ID())
	}
	return ids
}

func (noArchive) Open(archive.Archive) (archive.Handle, error) {
	return nil, errors.New("this stack keeps no archive")
}

func (s *Stack) startCoordinator(ctx context.Context, cfg Config, dep *deployment.Deployment) error {
	st := s.Stores
	launcher := &inproc.Launcher{CoordAddr: internalAddr, Secret: shardSecret, Driver: cfg.Driver, HeartbeatInterval: cfg.HeartbeatInterval}
	own := &coordsrv.Own{
		Orgs:     open.Orgs{},
		Platform: func(context.Context, string, string) (logdb.Platform, error) { return launcher.Platform(), nil },
		Backends: coordsrv.Backends{
			Notices: st.Notices, Coordination: st.Coord, Shards: st.Shards, Services: st.Sources, DeadLetters: st.DLQ,
		},
		// The shell's `git`, over the history the saves to tracked files are recorded in.
		Commands: func(interp *bash.Interpreter, owner shape.Added, _ string, cwd func() string, _ identity.Access, _, _ time.Time) {
			witrepo.RegisterCommand(interp, witrepo.Config{
				Mounts:  dep.Mounts.Config(mounts.Session{Owner: owner}),
				Source:  s.History,
				Journal: s.History,
				Cwd:     cwd,
			})
		},
	}

	computeClient, err := compute.NewClient(computeAddr)
	if err != nil {
		return err
	}
	s.stops = append(s.stops, func() { computeClient.Close() })

	notifier := coordinator.NewNotifier(dep.Backends.Notify, dep.AlertTargets...)
	coordCfg := coordsrv.CoordinatorConfig(dep, own, coordinator.CoordinatorConfig{
		Compute:  computeClient,
		Notifier: notifier,
		Tail:     coordinator.NewTailBroker(),
		Ingest:   coordinator.NewRingBuffer(1_000_000),
		DLQ:      st.DLQ,
		Usage:    coordinator.NewCustomerUsageStats(),
	})
	coord := coordinator.NewCoordinator(coordCfg)
	s.Coord = coord
	coord.StartDrain(ctx)

	prov, err := logdb.Start(logdb.Config{
		Ctx: ctx, Shards: st.Shards, Services: st.Sources, ShardSecret: shardSecret,
		Holder: holder, Leases: st.Coord,
	}, launcher.Platform())
	if err != nil {
		return fmt.Errorf("logdb.Start: %w", err)
	}
	coord.Provisioner = prov
	s.stops = append(s.stops, func() { launcher.Close() })
	coord.StartDLQReplay(ctx, time.Minute, prov.IsLeader)

	runtime := new(atomic.Pointer[config.Runtime])
	runtime.Store(config.Defaults())
	(&coordinator.CronExecutor{Coord: coord, Notifier: notifier, Holder: holder, Claims: st.Coord}).Start(ctx)

	svc := &coordsvc.Server{
		Coord: coord, Tokens: dep.Backends.Tokens, Sources: dep.Backends.Sources,
		Authz: coordCfg.Authz, CfgPtr: runtime, ShardSecret: shardSecret,
	}
	// One service on two listeners, as the coordinator serves it: the api's
	// takes every method, and the shards' only the ones they call.
	newGRPC := func(allowed, noJWT map[string]bool) *grpc.Server {
		unary := []grpc.UnaryServerInterceptor{weftsdk.GRPC.UnaryServerInterceptor()}
		stream := []grpc.StreamServerInterceptor{weftsdk.GRPC.StreamServerInterceptor()}
		if allowed != nil {
			unary = append(unary, coordsvc.OnlyUnaryInterceptor(allowed))
			stream = append(stream, coordsvc.OnlyStreamInterceptor(allowed))
		}
		authUnary, authStream := dep.Authn.GRPC.Interceptors(noJWT)
		return grpc.NewServer(append(transport.ServerOptions(),
			grpc.MaxRecvMsgSize(runtime.Load().GRPCMaxRecvBytes),
			grpc.KeepaliveEnforcementPolicy(grpckeepalive.ServerEnforcement),
			grpc.ChainUnaryInterceptor(append(unary, authUnary...)...),
			grpc.ChainStreamInterceptor(append(stream, authStream...)...),
		)...)
	}
	local := newGRPC(nil, coordsvc.PublicMethods)
	internal := newGRPC(coordsvc.InternalMethods, coordsvc.InternalMethods)
	pb.RegisterWeftCoordinatorServer(local, svc)
	pb.RegisterWeftCoordinatorServer(internal, svc)
	if err := s.serve(internal, internalAddr); err != nil {
		return err
	}
	return s.serve(local, coordAddr)
}

func (s *Stack) startAPI(ctx context.Context, cfg Config, dep *deployment.Deployment) error {
	api := weftapi.NewServer(coordAddr, "")
	api.SetIdentity(dep.Authn.API)
	if err := api.Connect(); err != nil {
		return fmt.Errorf("api: connect to coordinator: %w", err)
	}
	s.stops = append(s.stops, api.Close)
	api.SetAccess(dep.Access)
	b := dep.Backends
	api.SetTokens(b.Tokens)
	api.SetSources(b.Sources)
	api.SetCrons(b.Crons)
	api.SetBins(b.Bins)
	api.SetDashboards(b.Dashboards)
	api.SetNotify(b.Notify)
	api.SetIngestFailures(b.IngestFailures)
	api.SetMounts(dep.Mounts)
	runtime := new(atomic.Pointer[config.Runtime])
	runtime.Store(config.Defaults())
	api.SetConfig(runtime)
	if cfg.Routes != nil {
		api.Extend(cfg.Routes(s.Stores))
	}
	s.Handler = api.Handler()
	return nil
}
