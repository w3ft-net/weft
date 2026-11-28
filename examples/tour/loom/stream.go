package loom

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	weft "github.com/w3ft-net/weft-go"
)

// DefaultStreams is the tour's six streams, in the form Parse reads.
//
//go:embed streams.yaml
var DefaultStreams []byte

// Stream is one app's log in one env.
type Stream struct {
	App        string `yaml:"app"`
	Env        string `yaml:"env"`
	Log        string `yaml:"log"`
	Shape      string `yaml:"shape"`
	ErrorRatio string `yaml:"error_ratio"`
}

// Parse reads a streams file.
func Parse(raw []byte) ([]Stream, error) {
	var c struct {
		Streams []Stream `yaml:"streams"`
	}
	if err := yaml.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	if len(c.Streams) == 0 {
		return nil, fmt.Errorf("no streams")
	}
	for i, s := range c.Streams {
		if s.App == "" || s.Env == "" || s.Shape == "" {
			return nil, fmt.Errorf("streams[%d] missing app/env/shape", i)
		}
		if s.ErrorRatio == "" {
			c.Streams[i].ErrorRatio = "0.05"
		}
	}
	return c.Streams, nil
}

// Run writes every stream to the sink open returns for it, until ctx is
// cancelled. Each stream is a goroutine; each env that has api, edge and worker
// also gets the checkout chains, which write to those three sinks.
func Run(ctx context.Context, streams []Stream, open func(Stream) (Sink, error)) error {
	sinks := make(map[string]Sink, len(streams))
	type run struct {
		s        Stream
		shape, e RateShape
	}
	var runs []run
	for _, s := range streams {
		shape, err := ParseShape(s.Shape)
		if err != nil {
			return fmt.Errorf("%s/%s shape %q: %w", s.App, s.Env, s.Shape, err)
		}
		e, err := ParseErrorRatio(s.ErrorRatio)
		if err != nil {
			return fmt.Errorf("%s/%s error_ratio %q: %w", s.App, s.Env, s.ErrorRatio, err)
		}
		sink, err := open(s)
		if err != nil {
			return err
		}
		sinks[s.App+"@"+s.Env] = sink
		runs = append(runs, run{s, shape, e})
	}
	var wg sync.WaitGroup
	for _, r := range runs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			RunStream(ctx, r.s.App, sinks[r.s.App+"@"+r.s.Env], r.shape, r.e)
		}()
	}
	seen := map[string]bool{}
	for _, s := range streams {
		if seen[s.Env] {
			continue
		}
		seen[s.Env] = true
		api, edge, worker := sinks["api@"+s.Env], sinks["edge@"+s.Env], sinks["worker@"+s.Env]
		if api == nil || edge == nil || worker == nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			RunChains(ctx, s.Env, api, edge, worker)
		}()
	}
	wg.Wait()
	return nil
}

// Sink is where a stream writes its lines, one per Write; Name says whose it is.
// An *os.File is one.
type Sink interface {
	io.Writer
	Name() string
}

// RunStream mirrors the Python main loop: recompute rate every 250ms,
// accumulate fractional tokens, emit one line per whole token.
//
// Each stream has its own *rand.Rand seeded from time + app + env so a
// restart doesn't replay yesterday's content but two streams under the
// same process don't share state either.
func RunStream(ctx context.Context, app string, out Sink, shape, errShape RateShape) {
	const step = 250 * time.Millisecond

	rng := newRNG(app + "@" + out.Name())
	started := time.Now()
	last := started
	var accumulator float64

	t := time.NewTicker(step)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			elapsed := now.Sub(started).Seconds()
			tick := now.Sub(last).Seconds()
			last = now

			rate := shape.At(elapsed)
			ratio := clamp01(errShape.At(elapsed))
			accumulator += rate * tick

			for accumulator >= 1.0 {
				level := pickLevel(rng, ratio)
				if _, err := fmt.Fprintln(out, LineFor(rng, app, level, weft.NewTraceID())); err != nil {
					log.Printf("loom-producer: write %s: %v", out.Name(), err)
					return
				}
				accumulator -= 1.0
			}
		}
	}
}

func clamp01(x float64) float64 {
	if x < 0 {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}

func newRNG(salt string) *rand.Rand {
	// PCG seed pair: nanoseconds + a cheap hash of the salt string.
	// Salt comes from the per-stream identity so two streams launched
	// in the same nanosecond still diverge.
	var h uint64 = 1469598103934665603
	for i := 0; i < len(salt); i++ {
		h ^= uint64(salt[i])
		h *= 1099511628211
	}
	return rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), h))
}
