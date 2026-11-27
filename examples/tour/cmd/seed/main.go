// Command seed fills a running tour stack with the Loom Inc demo: it mints the
// producer's env tokens, then waits for the producer's first lines and writes
// the scripts, crons, dashboard and notification config the tour reads.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/w3ft-net/weft/examples/tour/seed"
)

func main() {
	api := flag.String("api", "http://api:8080", "the api's base URL")
	tokens := flag.String("tokens-out", "/run/loom/tokens.env", "where the producer reads its tokens from")
	wait := flag.Duration("wait", 10*time.Minute, "how long to wait for the producer's first lines")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	err := seed.Run(ctx, seed.Config{
		Client: &seed.Client{
			Base:     *api,
			User:     os.Getenv("WEFT_BASIC_AUTH_USER"),
			Password: os.Getenv("WEFT_BASIC_AUTH_PASSWORD"),
		},
		TokensOut: *tokens,
		Wait:      *wait,
		Logf:      log.Printf,
	})
	if err != nil {
		log.Fatalf("seed: %v", err)
	}
	log.Print("seed: done")
}
