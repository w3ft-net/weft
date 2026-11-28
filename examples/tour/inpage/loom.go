package inpage

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/metadata"

	"github.com/w3ft-net/weft/examples/tour/loom"
	"github.com/w3ft-net/weft/examples/tour/seed"
	weftingest "github.com/w3ft-net/weft/ingest"
	pb "github.com/w3ft-net/weft/proto/weftpb"
	"github.com/w3ft-net/weft/transport"
)

// sampleLines is how many lines a source sends before it can be configured, as
// weftd's sampler does.
const sampleLines = 50

// SeedLoom plays the tour's deployment against the stack: the seed that sets up
// the demo and the producer that feeds it, both over the api and the ingest
// stream a real agent uses, with an agent token the api mints. It returns once the
// seed is done, with the producer still running until ctx ends.
func (s *Stack) SeedLoom(ctx context.Context, logf func(format string, args ...any)) error {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	client := &seed.Client{Base: "http://stack", HTTP: &http.Client{Transport: stackRoundTripper{s}}}
	return seed.Run(ctx, seed.Config{
		Client: client,
		Poll:   time.Second,
		Logf:   logf,
		Tokens: func(tokens map[string]string) error { return s.startProducer(ctx, tokens, logf) },
	})
}

// startProducer streams the Loom logs into the coordinator, one ingest stream per
// env under that env's token.
func (s *Stack) startProducer(ctx context.Context, tokens map[string]string, logf func(string, ...any)) error {
	streams, err := loom.Parse(loom.DefaultStreams)
	if err != nil {
		return err
	}
	conn, err := transport.NewClient(coordAddr)
	if err != nil {
		return fmt.Errorf("connect to the coordinator: %w", err)
	}
	coord := pb.NewWeftCoordinatorClient(conn)
	ingest := map[string]*envStream{}
	for env, tok := range tokens {
		ctx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+tok)
		st, err := coord.IngestStream(ctx)
		if err != nil {
			conn.Close()
			return fmt.Errorf("open the %s ingest stream: %w", env, err)
		}
		ingest[env] = &envStream{stream: st}
	}
	go func() {
		defer conn.Close()
		defer func() {
			for _, e := range ingest {
				e.stream.CloseAndRecv()
			}
		}()
		err := loom.Run(ctx, streams, func(st loom.Stream) (loom.Sink, error) {
			tok, ok := tokens[st.Env]
			if !ok {
				return nil, fmt.Errorf("no token for env %q", st.Env)
			}
			k := &sink{app: st.App, env: st.Env, token: tok, ingest: ingest[st.Env], coord: coord, ctx: ctx, logf: logf}
			go k.refreshSchema()
			return k, nil
		})
		if err != nil {
			logf("producer: %v", err)
		}
	}()
	return nil
}

// envStream is an env's ingest stream, which takes one sender at a time.
type envStream struct {
	mu     sync.Mutex
	stream pb.WeftCoordinator_IngestStreamClient
}

// sink is one app's log in one env, as weftd tails it. A source is sampled first
// and nothing is sent until it has a schema: a row for a service the coordinator
// has not seen onboards it with no schema at all, as a raw producer's would be. So
// the lines wait (weftd's wait on disk), the first sampleLines go as the sample the
// source is configured from, and once its schema arrives they are sent, parsed by it.
type sink struct {
	app, env, token string
	ingest          *envStream
	coord           pb.WeftCoordinatorClient
	ctx             context.Context
	logf            func(string, ...any)

	mu      sync.Mutex
	waiting []string // lines written before the schema arrived, oldest first
	sampled bool
	parser  *weftingest.Parser
	hash    string
}

// maxWaiting bounds the lines kept while waiting for a schema: the oldest go.
const maxWaiting = 20000

func (k *sink) Name() string { return k.app + "-" + k.env + ".log" }

func (k *sink) Write(p []byte) (int, error) {
	line := strings.TrimSuffix(string(p), "\n")
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.parser == nil {
		if len(k.waiting) == maxWaiting {
			k.waiting = k.waiting[1:]
		}
		k.waiting = append(k.waiting, line)
		if !k.sampled && len(k.waiting) >= sampleLines {
			k.sampled = true
			go k.submit(append([]string(nil), k.waiting[:sampleLines]...))
		}
		return len(p), nil
	}
	if err := k.send(line, time.Now()); err != nil {
		return 0, err
	}
	return len(p), nil
}

// send parses a line by the schema and sends it as a row. The caller holds k.mu.
func (k *sink) send(line string, at time.Time) error {
	row, _ := k.parser.ParseLine(line, at)
	if row == nil {
		row = &pb.LogRow{Raw: line, TsUnixNs: at.UnixNano()}
	}
	row.Service, row.Instance, row.Deployment = k.app, "loom-"+k.env, "loom-producer"
	k.ingest.mu.Lock()
	defer k.ingest.mu.Unlock()
	return k.ingest.stream.Send(row)
}

// refreshSchema is weftd's schema refresher: it asks the coordinator for the
// source's schema and installs a parser when it has one, or a new one, then sends
// what waited. It polls faster than the agent's minute: the page has none to spare.
func (k *sink) refreshSchema() {
	for {
		k.mu.Lock()
		wait := 5 * time.Second
		if k.parser == nil {
			wait = time.Second
		}
		k.mu.Unlock()
		select {
		case <-k.ctx.Done():
			return
		case <-time.After(wait):
		}
		st, err := k.coord.GetSourceStatus(k.ctx, &pb.GetSourceStatusRequest{Token: k.token, Service: k.app})
		if err != nil {
			k.logf("source status %s/%s: %v", k.app, k.env, err)
			continue
		}
		k.mu.Lock()
		if st.Status != "configured" || st.SchemaYaml == "" || st.SchemaHash == k.hash {
			k.mu.Unlock()
			continue
		}
		schema, err := weftingest.LoadSchemaFromBytes([]byte(st.SchemaYaml))
		var p *weftingest.Parser
		if err == nil {
			schema.Service = k.app
			p, err = weftingest.NewParser(schema)
		}
		if err != nil {
			k.mu.Unlock()
			k.logf("schema %s/%s: %v", k.app, k.env, err)
			continue
		}
		k.parser, k.hash = p, st.SchemaHash
		// The schema reads each line's own timestamp; ingest time is only its fallback.
		for _, line := range k.waiting {
			if err := k.send(line, time.Now()); err != nil {
				k.logf("send %s/%s: %v", k.app, k.env, err)
				break
			}
		}
		k.waiting = nil
		k.mu.Unlock()
	}
}

// submit sends the sample that makes the source configurable.
func (k *sink) submit(lines []string) {
	_, err := k.coord.SubmitSample(k.ctx, &pb.SubmitSampleRequest{
		Token: k.token, Service: k.app, Instance: "loom-" + k.env, Deployment: "loom-producer", Lines: lines,
	})
	if err != nil {
		k.logf("sample %s/%s: %v", k.app, k.env, err)
	}
}

// stackRoundTripper carries an http.Client's requests to the api in this process.
type stackRoundTripper struct{ s *Stack }

func (t stackRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		var err error
		if body, err = io.ReadAll(req.Body); err != nil {
			return nil, err
		}
		req.Body.Close()
	}
	status, header, rc, err := t.s.Do(req.Context(), req.Method, req.URL.String(), req.Header, body)
	if err != nil {
		return nil, err
	}
	return &http.Response{
		Status: fmt.Sprintf("%d %s", status, http.StatusText(status)), StatusCode: status,
		Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: header, Body: rc, Request: req, ContentLength: -1,
	}, nil
}
