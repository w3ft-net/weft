//go:build !js

package server

// The shard node and the coordinator open DuckDB databases. A build for the
// browser links no DuckDB: its shards keep their logs elsewhere.
import _ "github.com/w3ft-net/weft/shard/duckdbdrv"
