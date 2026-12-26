package http2

import (
	"errors"
	"net"
	"sync"
	"testing"

	http "github.com/bogdanfinn/fhttp"
	"github.com/bogdanfinn/fhttp/http2/hpack"
)

// A read loop can look up cs in cc.streams and enter handleResponse concurrently
// with a write error closing the connection (cc.closeForError -> cs.bufPipe.CloseWithError).
// Initializing the response buffer must not race with CloseWithError or overwrite
// an already-closed pipe's error and Done channel.
func TestHandleResponseClosedPipe(t *testing.T) {
	for _, concurrent := range []bool{false, true} {
		name := "close-first"
		if concurrent {
			name = "concurrent"
		}
		t.Run(name, func(t *testing.T) {
			local, peer := net.Pipe()
			defer peer.Close()
			defer local.Close()

			cc := &ClientConn{
				t:       &Transport{DisableCompression: true},
				tconn:   local,
				streams: make(map[uint32]*clientStream),
			}
			cc.cond = sync.NewCond(&cc.mu)
			cs := cc.newStream()
			cs.req = &http.Request{Method: "GET"}

			rl := clientConnReadLoop{cc: cc}
			frame := &MetaHeadersFrame{
				HeadersFrame: &HeadersFrame{},
				Fields:       []hpack.HeaderField{{Name: ":status", Value: "200"}},
			}

			done := cs.bufPipe.Done()
			cause := errors.New("test connection closed")
			closed := make(chan struct{})
			go func() {
				_ = cc.closeForError(cause)
				close(closed)
			}()
			if !concurrent {
				<-closed
			}

			res, err := rl.handleResponse(cs, frame)
			<-closed
			if err != nil {
				t.Fatalf("handleResponse() unexpected error: %v", err)
			}
			if res == nil || res.Body == nil {
				t.Fatalf("handleResponse() returned nil response/body")
			}

			if got := cs.bufPipe.Err(); got != cause {
				t.Fatalf("bufPipe.Err() = %v, want %v (late headers overwrote closed pipe)", got, cause)
			}
			if cs.bufPipe.Done() != done {
				t.Fatal("bufPipe.Done() channel was replaced by late headers")
			}
			select {
			case <-done:
			default:
				t.Fatal("bufPipe.Done() not closed")
			}

			// Reading from res.Body must return cause immediately instead of blocking.
			readErr := make(chan error, 1)
			go func() {
				var buf [1]byte
				_, rerr := res.Body.Read(buf[:])
				readErr <- rerr
			}()
			if rerr := <-readErr; rerr != cause {
				t.Fatalf("res.Body.Read() err = %v, want %v", rerr, cause)
			}
		})
	}
}
