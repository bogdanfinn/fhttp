package http2

import (
	"bytes"
	"reflect"
	"testing"

	http "github.com/bogdanfinn/fhttp"
	"github.com/bogdanfinn/fhttp/http2/hpack"
)

// rawHeadersRoundTrip answers one request with x-b, X-A (sent lowercase on
// the wire as h2 requires) and x-b again, in that order, and returns the
// response the client saw.
func rawHeadersRoundTrip(t *testing.T, capture bool) *http.Response {
	ct := newClientTester(t)
	ct.tr.CaptureRawResponseHeaders = capture
	var resp *http.Response
	ct.client = func() error {
		req, _ := http.NewRequest("GET", "https://dummy.tld/", nil)
		res, err := ct.tr.RoundTrip(req)
		resp = res
		return err
	}
	ct.server = func() error {
		ct.greet()
		for {
			f, err := ct.fr.ReadFrame()
			if err != nil {
				return err
			}
			hf, ok := f.(*HeadersFrame)
			if !ok {
				continue
			}
			var buf bytes.Buffer
			enc := hpack.NewEncoder(&buf)
			enc.WriteField(hpack.HeaderField{Name: ":status", Value: "200"})
			enc.WriteField(hpack.HeaderField{Name: "x-b", Value: "1"})
			enc.WriteField(hpack.HeaderField{Name: "x-a", Value: "2"})
			enc.WriteField(hpack.HeaderField{Name: "x-b", Value: "3"})
			ct.fr.WriteHeaders(HeadersFrameParam{
				StreamID:      hf.StreamID,
				EndHeaders:    true,
				EndStream:     true,
				BlockFragment: buf.Bytes(),
			})
			return nil
		}
	}
	ct.run()
	return resp
}

func TestTransportCaptureRawResponseHeaders(t *testing.T) {
	resp := rawHeadersRoundTrip(t, true)
	want := []http.RawHeader{{Name: "x-b", Value: "1"}, {Name: "x-a", Value: "2"}, {Name: "x-b", Value: "3"}}
	if !reflect.DeepEqual(resp.RawHeaders, want) {
		t.Errorf("RawHeaders = %v, want %v", resp.RawHeaders, want)
	}
	if got := resp.Header.Values("X-B"); !reflect.DeepEqual(got, []string{"1", "3"}) {
		t.Errorf("Header X-B = %v", got)
	}
}

func TestTransportRawResponseHeadersOffByDefault(t *testing.T) {
	resp := rawHeadersRoundTrip(t, false)
	if resp.RawHeaders != nil {
		t.Errorf("RawHeaders = %v without capture", resp.RawHeaders)
	}
	if resp.Header.Get("X-A") != "2" {
		t.Errorf("Header = %v", resp.Header)
	}
}
