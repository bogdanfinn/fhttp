package http2

import (
	"bytes"
	"fmt"
	"testing"

	http "github.com/bogdanfinn/fhttp"
	"github.com/bogdanfinn/fhttp/http2/hpack"
)

// DATA that arrives for a stream the client has already reset is handed back
// to the server with a connection-level WINDOW_UPDATE. The client never took
// those bytes from its own count of the connection window, so it must not add
// them to it either; otherwise the count drifts above the real window and the
// read path stops returning the bytes the application reads.
func TestTransportDataOnResetStreamKeepsConnInflow(t *testing.T) {
	ct := newClientTester(t)
	const dataLen = 1024
	serverGotWindowUpdate := make(chan struct{})

	ct.client = func() error {
		cc, err := ct.tr.NewClientConn(ct.cc)
		if err != nil {
			return err
		}
		defer cc.Close()

		cc.mu.Lock()
		before := cc.inflow.available()
		cc.mu.Unlock()

		req, _ := http.NewRequest("GET", "https://dummy.tld/", nil)
		res, err := cc.RoundTrip(req)
		if err != nil {
			return err
		}
		// Close the body without reading it: the client resets the
		// stream and forgets it.
		res.Body.Close()

		<-serverGotWindowUpdate

		cc.mu.Lock()
		after := cc.inflow.available()
		cc.mu.Unlock()
		if after != before {
			return fmt.Errorf("connection inflow = %d after DATA on a reset stream, want %d (drifted by %d)", after, before, after-before)
		}
		return nil
	}
	ct.server = func() error {
		ct.greet()
		var streamID uint32
		for streamID == 0 {
			f, err := ct.fr.ReadFrame()
			if err != nil {
				return fmt.Errorf("reading request headers: %v", err)
			}
			if hf, ok := f.(*HeadersFrame); ok {
				streamID = hf.StreamID
			}
		}

		var buf bytes.Buffer
		enc := hpack.NewEncoder(&buf)
		enc.WriteField(hpack.HeaderField{Name: ":status", Value: "200"})
		if err := ct.fr.WriteHeaders(HeadersFrameParam{
			StreamID:      streamID,
			EndHeaders:    true,
			BlockFragment: buf.Bytes(),
		}); err != nil {
			return err
		}

		for {
			f, err := ct.fr.ReadFrame()
			if err != nil {
				return fmt.Errorf("waiting for RST_STREAM: %v", err)
			}
			if rf, ok := f.(*RSTStreamFrame); ok && rf.StreamID == streamID {
				break
			}
		}

		if err := ct.fr.WriteData(streamID, false, make([]byte, dataLen)); err != nil {
			return err
		}

		for {
			f, err := ct.fr.ReadFrame()
			if err != nil {
				return fmt.Errorf("waiting for WINDOW_UPDATE: %v", err)
			}
			if wf, ok := f.(*WindowUpdateFrame); ok && wf.StreamID == 0 {
				if wf.Increment != dataLen {
					return fmt.Errorf("connection WINDOW_UPDATE increment = %d, want %d", wf.Increment, dataLen)
				}
				close(serverGotWindowUpdate)
				return nil
			}
		}
	}
	ct.run()
}
