package http

import (
	"bufio"
	"io"
	"net/textproto"
	"reflect"
	"strings"
	"testing"
)

// issue150Line is the header that made tls-client issue #150 fail: the
// hyphens are U+2010, which are not valid in a header name.
const issue150Line = "Strict‐Transport‐Security: max‐age=63072000"

func rawResponse(headerLines ...string) string {
	return "HTTP/1.1 200 OK\r\n" + strings.Join(headerLines, "\r\n") + "\r\nContent-Length: 5\r\n\r\nhello"
}

// stdlibHeaderError returns the error net/textproto gives for the header
// block of raw, which is what fhttp returns today.
func stdlibHeaderError(t *testing.T, raw string) string {
	t.Helper()
	tp := textproto.NewReader(bufio.NewReader(strings.NewReader(raw)))
	if _, err := tp.ReadLine(); err != nil {
		t.Fatal(err)
	}
	_, err := tp.ReadMIMEHeader()
	if err == nil {
		t.Fatalf("stdlib accepted %q", raw)
	}
	return err.Error()
}

func readTestResponse(t *testing.T, raw string, opts readHeaderOpts) (*Response, error) {
	t.Helper()
	return readResponse(bufio.NewReader(strings.NewReader(raw)), nil, opts)
}

func TestReadResponseStrictUnchanged(t *testing.T) {
	raw := rawResponse("Content-Type: text/plain", issue150Line)
	want := stdlibHeaderError(t, raw)
	for _, opts := range []readHeaderOpts{{}, {capture: true}} {
		_, err := readTestResponse(t, raw, opts)
		if err == nil || err.Error() != want {
			t.Errorf("opts %+v: got %v, want %q", opts, err, want)
		}
	}
	if _, err := ReadResponse(bufio.NewReader(strings.NewReader(raw)), nil); err == nil || err.Error() != want {
		t.Errorf("ReadResponse: got %v, want %q", err, want)
	}
}

func TestReadResponseLenientSkipsMalformed(t *testing.T) {
	resp, err := readTestResponse(t, rawResponse("Content-Type: text/plain", issue150Line), readHeaderOpts{lenient: true})
	if err != nil {
		t.Fatalf("lenient parse failed: %v", err)
	}
	if resp.Header.Get("Content-Type") != "text/plain" || resp.Header.Get("Content-Length") != "5" {
		t.Errorf("headers = %v", resp.Header)
	}
	for k := range resp.Header {
		if strings.Contains(k, "‐") {
			t.Errorf("malformed header kept: %q", k)
		}
	}
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "hello" {
		t.Errorf("body = %q", body)
	}
}

func TestReadResponseLenientEdgeLines(t *testing.T) {
	cases := map[string]string{
		"no colon":                   rawResponse("Content-Type: text/plain", "NoColonHere"),
		"empty name":                 rawResponse("Content-Type: text/plain", ": empty-name"),
		"colon only on continuation": rawResponse("Content-Type: text/plain", "NoColon\r\n x: y"),
		"control in value":           rawResponse("Content-Type: text/plain", "X-Bad: a\x01b"),
		"leading space":              "HTTP/1.1 200 OK\r\n  leading: space\r\nContent-Type: text/plain\r\nContent-Length: 5\r\n\r\nhello",
	}
	for name, raw := range cases {
		want := stdlibHeaderError(t, raw)
		if _, err := readTestResponse(t, raw, readHeaderOpts{capture: true}); err == nil || err.Error() != want {
			t.Errorf("%s strict: got %v, want %q", name, err, want)
		}

		resp, err := readTestResponse(t, raw, readHeaderOpts{lenient: true, capture: true})
		if err != nil {
			t.Errorf("%s lenient: %v", name, err)
			continue
		}
		if resp.Header.Get("Content-Type") != "text/plain" {
			t.Errorf("%s lenient: headers = %v", name, resp.Header)
		}
		body, _ := io.ReadAll(resp.Body)
		if string(body) != "hello" {
			t.Errorf("%s lenient: body = %q", name, body)
		}
	}
}

func TestReadResponseCaptureRaw(t *testing.T) {
	resp, err := readTestResponse(t, rawResponse("x-lower: 1", "X-Mixed-Case: 2", "x-lower: 3"), readHeaderOpts{capture: true})
	if err != nil {
		t.Fatal(err)
	}
	want := []RawHeader{{"x-lower", "1"}, {"X-Mixed-Case", "2"}, {"x-lower", "3"}, {"Content-Length", "5"}}
	if !reflect.DeepEqual(resp.RawHeaders, want) {
		t.Errorf("RawHeaders = %v, want %v", resp.RawHeaders, want)
	}
	if resp.Header.Get("X-Lower") != "1" || !reflect.DeepEqual(resp.Header.Values("X-Lower"), []string{"1", "3"}) {
		t.Errorf("canonical access broken: %v", resp.Header)
	}
}

func TestReadResponseCaptureOffLeavesNil(t *testing.T) {
	resp, err := readTestResponse(t, rawResponse("x-lower: 1"), readHeaderOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if resp.RawHeaders != nil {
		t.Errorf("RawHeaders = %v without capture", resp.RawHeaders)
	}
}

func TestReadResponseContinuationLine(t *testing.T) {
	raw := rawResponse("X-A: one\r\n two")
	for _, opts := range []readHeaderOpts{{}, {lenient: true}, {capture: true}, {lenient: true, capture: true}} {
		resp, err := readTestResponse(t, raw, opts)
		if err != nil {
			t.Fatalf("opts %+v: %v", opts, err)
		}
		if got := resp.Header.Get("X-A"); got != "one two" {
			t.Errorf("opts %+v: X-A = %q", opts, got)
		}
	}
}
