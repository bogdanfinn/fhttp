// Copyright 2026 The fhttp Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package http2

import (
	"bytes"
	"fmt"
	"io"
	"testing"

	http "github.com/bogdanfinn/fhttp"
	"github.com/bogdanfinn/fhttp/http2/hpack"
)

// TestTransportStreamRefreshIgnoresPeerWindow checks that how often we refill a
// stream's receive window depends on the window we advertised, not on the
// SETTINGS_INITIAL_WINDOW_SIZE of the peer, which only limits what we send.
func TestTransportStreamRefreshIgnoresPeerWindow(t *testing.T) {
	const largeWindow = 6291456 // what Chrome advertises

	for _, tt := range []struct {
		name                  string
		ourWindow, peerWindow uint32
		wantFirst             uint32 // smallest first refill we accept
		below                 uint32 // and the first refill has to stay below this
	}{
		{"large window, small peer window", largeWindow, 65536, largeWindow / 2, largeWindow},
		{"large window, large peer window", largeWindow, largeWindow, largeWindow / 2, largeWindow},
		{"small window, small peer window", 131072, 65536, 16384, 65536},
		{"small window, large peer window", 131072, largeWindow, 16384, 65536},
	} {
		t.Run(tt.name, func(t *testing.T) {
			testStreamRefresh(t, tt.ourWindow, tt.peerWindow, tt.wantFirst, tt.below)
		})
	}
}

func testStreamRefresh(t *testing.T, ourWindow, peerWindow, wantFirst, below uint32) {
	const chunk = 8 << 10
	bodySize := int(ourWindow/chunk) * chunk // exactly fills the advertised window

	ct := newClientTester(t)
	ct.tr.Settings = map[SettingID]uint32{SettingInitialWindowSize: ourWindow}
	ct.tr.SettingsOrder = []SettingID{SettingInitialWindowSize}

	ct.client = func() error {
		req, _ := http.NewRequest("GET", "https://dummy.tld/", nil)
		res, err := ct.tr.RoundTrip(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		// Read in small steps, so a refill cannot be large just because one
		// Read returned a lot at once.
		// The wrappers hide io.ReaderFrom, which would bring its own buffer.
		n, err := io.CopyBuffer(struct{ io.Writer }{io.Discard}, struct{ io.Reader }{res.Body}, make([]byte, chunk))
		if err != nil {
			return fmt.Errorf("read %d bytes: %v", n, err)
		}
		if n != int64(bodySize) {
			return fmt.Errorf("read %d bytes, want %d", n, bodySize)
		}
		return nil
	}

	ct.server = func() error {
		ct.greet(Setting{SettingInitialWindowSize, peerWindow})
		hf, err := ct.firstHeaders()
		if err != nil {
			return err
		}
		id := hf.StreamID

		writeErr := make(chan error, 1)
		refilled := make(chan struct{})
		go func() {
			var buf bytes.Buffer
			hpack.NewEncoder(&buf).WriteField(hpack.HeaderField{Name: ":status", Value: "200"})
			ct.fr.WriteHeaders(HeadersFrameParam{StreamID: id, EndHeaders: true, BlockFragment: buf.Bytes()})
			data := make([]byte, chunk)
			for sent := 0; sent < bodySize; sent += chunk {
				last := sent+chunk == bodySize
				if last {
					// Keep the stream open until the refill was seen.
					<-refilled
				}
				if err := ct.fr.WriteData(id, last, data); err != nil {
					writeErr <- err
					return
				}
			}
			writeErr <- nil
		}()

		for {
			f, err := ct.fr.ReadFrame()
			if err != nil {
				return err
			}
			wuf, ok := f.(*WindowUpdateFrame)
			if !ok || wuf.StreamID != id {
				continue
			}
			close(refilled)
			if wuf.Increment < wantFirst || wuf.Increment >= below {
				t.Errorf("first stream WINDOW_UPDATE = %d, want between %d and %d", wuf.Increment, wantFirst, below)
			}
			break
		}
		// Keep reading so later refills do not block the client.
		go io.Copy(io.Discard, ct.sc)
		return <-writeErr
	}
	ct.run()
}
