// loom-producer drives the synthetic Loom Inc log streams in prod.
//
// One process, one goroutine per (app, env) stream, appending to its
// own log file at the rate set by the stream's shape and at its error
// proportion. A weftd per env tails the files and forwards them to the
// coordinator under the env-bound agent token (deploy/producer-entrypoint.sh).
//
// Usage:
//
//	loom-producer --config /etc/loom-producer/streams.yaml
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/w3ft-net/weft/examples/tour/loom"
)

func main() {
	cfgPath := flag.String("config", "/etc/loom-producer/streams.yaml", "stream spec file")
	flag.Parse()

	raw, err := os.ReadFile(*cfgPath)
	if err != nil {
		log.Fatalf("loom-producer: %v", err)
	}
	streams, err := loom.Parse(raw)
	if err != nil {
		log.Fatalf("loom-producer: %s: %v", *cfgPath, err)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	// Files are opened once up front: the checkout chains write to api, edge and
	// worker's files for an env, not just their own ambient stream's. O_APPEND
	// writes of one line are atomic, so ambient and chain writers need no mutex.
	var files []*os.File
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	err = loom.Run(ctx, streams, func(s loom.Stream) (loom.Sink, error) {
		if s.Log == "" {
			return nil, fmt.Errorf("%s/%s: no log path", s.App, s.Env)
		}
		if err := os.MkdirAll(filepath.Dir(s.Log), 0o755); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(s.Log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
		log.Printf("loom-producer: %s/%s shape=%s error_ratio=%s log=%s", s.App, s.Env, s.Shape, s.ErrorRatio, s.Log)
		return f, nil
	})
	if err != nil {
		log.Fatalf("loom-producer: %v", err)
	}
	log.Print("loom-producer: shutdown complete")
}
