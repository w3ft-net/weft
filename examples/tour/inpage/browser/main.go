//go:build js && wasm

// Command browser is the tour's whole stack as one wasm program for a page. It
// runs the api, coordinator, compute and a shard over PGlite, then offers the
// page one function:
//
//	await weftStack.ready                      // the stack is up
//	await weftStack.seed()                     // the tour's demo is set up and its logs flowing
//	await weftStack.fetch(url, init)           // a Response, from the api in this page
//
// weftStack.fetch is fetch for the api's paths, so the page can route
// "/api/..." to it and run the web app and the shell wasm unchanged. The page
// must define weftOpenDatabase(id) first: it opens a PGlite.
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"syscall/js"
	"time"

	weft "github.com/w3ft-net/weft-go"

	weftapi "github.com/w3ft-net/weft/api"
	"github.com/w3ft-net/weft/backends/mem"
	"github.com/w3ft-net/weft/examples/tour/inpage"
	"github.com/w3ft-net/weft/examples/tour/tour"
	"github.com/w3ft-net/weft/ext/backends/logs/postgres"
	"github.com/w3ft-net/weft/ext/backends/logs/postgres/pglite"
)

func main() {
	tour.RegisterNotice()
	api := js.Global().Get("Object").New()
	js.Global().Set("weftStack", api)

	ready := newPromise(func(resolve, reject js.Value) {
		go func() {
			stack, err := inpage.Start(context.Background(), inpage.Config{
				Driver:            postgres.Driver(pglite.Connect(js.Global().Get("weftOpenDatabase"))),
				HeartbeatInterval: time.Second,
				Routes: func(st *mem.Stores) func(*weftapi.Routes) {
					return tour.Extension{Progress: tour.NewMemory(), Notices: st.Notices}.Routes
				},
			})
			if err != nil {
				reject.Invoke(js.Global().Get("Error").New(err.Error()))
				return
			}
			api.Set("fetch", js.FuncOf(func(_ js.Value, a []js.Value) any { return fetch(stack, a) }))
			// seed plays the tour's deployment: the demo's scripts, crons and
			// dashboard, and the Loom producer feeding the stack until the page ends.
			api.Set("seed", js.FuncOf(func(js.Value, []js.Value) any {
				return newPromise(func(resolve, reject js.Value) {
					go func() {
						if err := stack.SeedLoom(context.Background(), logf); err != nil {
							reject.Invoke(js.Global().Get("Error").New(err.Error()))
							return
						}
						resolve.Invoke()
					}()
				})
			}))
			resolve.Invoke()
		}()
	})
	api.Set("ready", ready)
	select {}
}

func logf(format string, args ...any) { weft.Infof(context.Background(), "seed: "+format, args...) }

func newPromise(f func(resolve, reject js.Value)) js.Value {
	var fn js.Func
	fn = js.FuncOf(func(_ js.Value, a []js.Value) any {
		defer fn.Release()
		f(a[0], a[1])
		return nil
	})
	return js.Global().Get("Promise").New(fn)
}

// fetch answers fetch(url, init) from the api. It reads what the shell sends:
// method, headers, a string body and a signal.
func fetch(stack *inpage.Stack, a []js.Value) any {
	url := a[0].String()
	method, header, body := http.MethodGet, http.Header{}, []byte(nil)
	var signal js.Value
	if len(a) > 1 && a[1].Truthy() {
		init := a[1]
		if m := init.Get("method"); m.Truthy() {
			method = m.String()
		}
		if h := init.Get("headers"); h.Truthy() {
			entries := js.Global().Get("Object").Call("entries", h)
			if h.InstanceOf(js.Global().Get("Headers")) {
				entries = js.Global().Get("Array").Call("from", h.Call("entries"))
			}
			for i := 0; i < entries.Length(); i++ {
				e := entries.Index(i)
				header.Add(e.Index(0).String(), e.Index(1).String())
			}
		}
		if b := init.Get("body"); b.Type() == js.TypeString {
			body = []byte(b.String())
		}
		signal = init.Get("signal")
	}
	return newPromise(func(resolve, reject js.Value) {
		ctx, cancel := context.WithCancel(context.Background())
		if signal.Truthy() {
			signal.Call("addEventListener", "abort", js.FuncOf(func(js.Value, []js.Value) any { cancel(); return nil }))
		}
		go func() {
			defer recoverTo(reject)
			status, h, rc, err := stack.Do(ctx, method, url, header, body)
			if err != nil {
				cancel()
				reject.Invoke(js.Global().Get("TypeError").New(err.Error()))
				return
			}
			resolve.Invoke(response(ctx, cancel, status, h, rc))
		}()
	})
}

// response is a Response whose body streams from rc as the handler writes.
func response(ctx context.Context, cancel context.CancelFunc, status int, h http.Header, rc io.ReadCloser) js.Value {
	hdrs := js.Global().Get("Object").New()
	for k, vs := range h {
		if len(vs) > 0 {
			hdrs.Set(k, vs[0])
		}
	}
	init := js.Global().Get("Object").New()
	init.Set("status", status)
	init.Set("headers", hdrs)

	// These statuses may not carry a body, and a Response built with one throws.
	if status == http.StatusNoContent || status == http.StatusResetContent || status == http.StatusNotModified {
		io.Copy(io.Discard, rc)
		rc.Close()
		cancel()
		return js.Global().Get("Response").New(js.Null(), init)
	}

	// pull delivers one chunk per call, so a slow consumer slows the handler. The
	// funcs live as long as the page: the stream outlives this call.
	pull := js.FuncOf(func(_ js.Value, a []js.Value) any {
		ctrl := a[0]
		return newPromise(func(resolve, reject js.Value) {
			go func() {
				defer recoverTo(reject)
				buf := make([]byte, 32<<10)
				n, err := rc.Read(buf)
				if n > 0 {
					u := js.Global().Get("Uint8Array").New(n)
					js.CopyBytesToJS(u, buf[:n])
					ctrl.Call("enqueue", u)
				}
				if err != nil {
					rc.Close()
					cancel()
					ctrl.Call("close")
				}
				resolve.Invoke()
			}()
		})
	})
	cancelFn := js.FuncOf(func(js.Value, []js.Value) any { rc.Close(); cancel(); return nil })
	src := js.Global().Get("Object").New()
	src.Set("pull", pull)
	src.Set("cancel", cancelFn)
	return js.Global().Get("Response").New(js.Global().Get("ReadableStream").New(src), init)
}

// recoverTo turns a panic, which a JS exception inside a call becomes, into a
// rejection of the one request it came from: a panic here would end the stack.
func recoverTo(reject js.Value) {
	if r := recover(); r != nil {
		reject.Invoke(js.Global().Get("Error").New(fmt.Sprint(r)))
	}
}
