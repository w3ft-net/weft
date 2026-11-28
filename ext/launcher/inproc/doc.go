// Package inproc launches shards inside the coordinator's own process, on the
// process's in-process network (transport.Network). It is the launcher of a build
// that runs the whole stack as one program, where there are no instances to
// start: a browser.
package inproc
