// Command api is the open-source weft HTTP api: one group, one HTTP Basic
// credential, SQLite stores. The process itself is package server
// (cmd/api/server); this main supplies the open deployment. It imports no
// coordinator, so the binary is built without cgo.
package main

import (
	"log"

	"github.com/w3ft-net/weft/cmd/api/server"
	"github.com/w3ft-net/weft/examples/single-machine/local"
	_ "github.com/w3ft-net/weft/ext/backends/postgres"
	_ "github.com/w3ft-net/weft/ext/backends/sqlite"
)

func main() {
	fl := server.ParseFlags()
	stores, closeStores, err := fl.OpenBackend()
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer closeStores()
	open, err := local.Open(stores, local.WithBaseURL(fl.BaseURL))
	if err != nil {
		log.Fatalf("open deployment: %v", err)
	}
	server.Run(fl, open.Deployment, &server.Own{})
}
