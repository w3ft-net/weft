// Package postgres is the open build's Postgres control plane: every domain
// store of package sqlite, over one Postgres database. It exists so a single
// install can keep its control-plane state (sources, crons, shards, tokens)
// on a database it already runs, instead of a SQLite file on the
// coordinator's disk. The stores open their own tables; the database comes
// from pgdb.Open.
package postgres
