// Command api is the tour's api: the stock api with the tour's routes
// and the graduation notice. The tour's progress is one row in the stack's own
// SQLite database.
package main

import (
	"log"

	"github.com/w3ft-net/weft/cmd/api/server"
	"github.com/w3ft-net/weft/examples/tour/stack"
	"github.com/w3ft-net/weft/examples/tour/tour"
)

func main() {
	fl := server.ParseFlags()
	loc, closeOpen, err := stack.Open(fl.DBDSN)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer closeOpen()
	progress, err := tour.NewStore(loc.DB)
	if err != nil {
		log.Fatalf("open tour: %v", err)
	}
	tour.RegisterNotice()
	server.Run(fl, loc.Deployment, &server.Own{
		Extension: tour.Extension{Progress: progress, Notices: loc.Stores.Notices},
	})
}
