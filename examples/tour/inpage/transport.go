package inpage

import (
	"bytes"
	"context"
	"io"
	"net/http"

	"github.com/w3ft-net/weft/shell"
)

// Transport is how the shell reaches the api: shell.ExecTransport over the api's
// handler, in this process, with no socket. The response streams as the handler
// writes it.
func (s *Stack) Transport() shell.ExecTransport { return handlerTransport{s.Handler} }

type handlerTransport struct{ h http.Handler }

func (t handlerTransport) Post(ctx context.Context, url string, header map[string]string, body []byte) (*shell.ExecResponse, error) {
	h := http.Header{}
	for k, v := range header {
		h.Set(k, v)
	}
	status, _, rc, err := serveHTTP(ctx, t.h, http.MethodPost, url, h, body)
	if err != nil {
		return nil, err
	}
	return &shell.ExecResponse{Status: status, Body: rc}, nil
}

// Do runs one request against the api, in this process. The body streams as the
// handler writes it; closing it, or cancelling ctx, ends the handler's request.
func (s *Stack) Do(ctx context.Context, method, url string, header http.Header, body []byte) (status int, respHeader http.Header, respBody io.ReadCloser, err error) {
	return serveHTTP(ctx, s.Handler, method, url, header, body)
}

func serveHTTP(ctx context.Context, h http.Handler, method, url string, header http.Header, body []byte) (int, http.Header, io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return 0, nil, nil, err
	}
	for k, vs := range header {
		req.Header[k] = vs
	}
	pr, pw := io.Pipe()
	w := &responseStream{pw: pw, header: http.Header{}, started: make(chan struct{})}
	go func() {
		h.ServeHTTP(w, req)
		w.start(http.StatusOK) // a handler that wrote nothing
		pw.Close()
	}()
	select {
	case <-w.started:
	case <-ctx.Done():
		pr.CloseWithError(ctx.Err())
		return 0, nil, nil, ctx.Err()
	}
	// A cancelled request ends the body; the handler's own context is req's.
	context.AfterFunc(ctx, func() { pr.CloseWithError(ctx.Err()) })
	return w.status, w.header, pr, nil
}

// responseStream is an http.ResponseWriter whose body is a pipe a reader drains
// while the handler writes.
type responseStream struct {
	pw      *io.PipeWriter
	header  http.Header
	status  int
	started chan struct{}
}

func (w *responseStream) Header() http.Header { return w.header }

// start fixes the status, once, and lets the reader begin.
func (w *responseStream) start(code int) {
	select {
	case <-w.started:
	default:
		w.status = code
		close(w.started)
	}
}

func (w *responseStream) WriteHeader(code int) { w.start(code) }

func (w *responseStream) Write(b []byte) (int, error) {
	w.start(http.StatusOK)
	return w.pw.Write(b)
}

// Flush is nothing: a pipe has no buffer to flush.
func (w *responseStream) Flush() {}
