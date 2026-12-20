package http

import (
	"context"
	"fmt"
	"io"
	"net"
	stdhttp "net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type wantConnCtxKey struct{}

// Regression test: wantConn entries left behind in Transport.idleConnWait after
// a request completes (or is canceled) must not retain the request context or
// the delivered persistConn. Previously, a host that was dialed once and never
// returned an idle connection (e.g. Connection: close) kept wantConn.pc and
// wantConn.ctx alive indefinitely.
func TestTransportWantConnReleasedAfterGetConn(t *testing.T) {
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		w.Header().Set("Connection", "close")
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()
	srvAddr := srv.Listener.Addr().String()

	tr := &Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr == "slow.invalid:80" {
				select {
				case <-time.After(200 * time.Millisecond):
					return nil, fmt.Errorf("slow dial")
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			var d net.Dialer
			return d.DialContext(ctx, network, srvAddr)
		},
	}
	defer tr.CloseIdleConnections()
	cli := &Client{Transport: tr, Timeout: 5 * time.Second}

	const hosts = 50
	const canceled = 10
	var wg sync.WaitGroup
	for i := 0; i < hosts; i++ {
		ctx := context.WithValue(context.Background(), wantConnCtxKey{}, i)
		req, err := NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://host-%d.example/", i), nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Close = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := cli.Do(req)
			if err != nil {
				t.Errorf("GET %s: %v", req.URL, err)
				return
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}()
	}
	for i := 0; i < canceled; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		req, _ := NewRequestWithContext(ctx, "GET", "http://slow.invalid/", nil)
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer cancel()
			if resp, err := cli.Do(req); err == nil {
				resp.Body.Close()
				t.Errorf("expected canceled dial error")
			}
		}()
	}
	wg.Wait()
	// Let dialConnFor goroutines for canceled dials observe cancellation and exit.
	time.Sleep(300 * time.Millisecond)

	tr.idleMu.Lock()
	defer tr.idleMu.Unlock()
	if len(tr.idleConnWait) == 0 {
		t.Fatal("expected idleConnWait entries for one-shot hosts; test no longer exercises the queue")
	}
	for key, q := range tr.idleConnWait {
		check := func(w *wantConn) {
			if ctx := w.getCtxForDial(); ctx != nil {
				t.Errorf("idleConnWait[%v] retains request context", key)
			}
			if n := len(w.result); n != 0 {
				t.Errorf("idleConnWait[%v] retains %d undelivered result(s)", key, n)
			}
		}
		for i := q.headPos; i < len(q.head); i++ {
			check(q.head[i])
		}
		for _, w := range q.tail {
			check(w)
		}
	}
}
