package http_test

import (
	"bufio"
	"io"
	"net"
	"reflect"
	"strings"
	"testing"

	http "github.com/bogdanfinn/fhttp"
)

// rawServer answers every request on a fresh connection with response,
// written as is. It returns the URL to request.
func rawServer(t *testing.T, response string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				for {
					line, err := br.ReadString('\n')
					if err != nil {
						return
					}
					if line == "\r\n" {
						break
					}
				}
				io.WriteString(c, response)
			}(c)
		}
	}()
	return "http://" + ln.Addr().String() + "/"
}

const issue150Response = "HTTP/1.1 200 OK\r\n" +
	"x-lower: a\r\n" +
	"Strict‐Transport‐Security: max‐age=63072000\r\n" +
	"X-Mixed-Case: b\r\n" +
	"Content-Length: 2\r\n" +
	"Connection: close\r\n" +
	"\r\n" +
	"ok"

func getRaw(t *testing.T, tr *http.Transport, url string) (*http.Response, error) {
	t.Helper()
	t.Cleanup(tr.CloseIdleConnections)
	resp, err := (&http.Client{Transport: tr}).Get(url)
	if err == nil {
		t.Cleanup(func() { resp.Body.Close() })
	}
	return resp, err
}

func TestTransportMalformedHeaderFailsByDefault(t *testing.T) {
	_, err := getRaw(t, &http.Transport{}, rawServer(t, issue150Response))
	if err == nil || !strings.Contains(err.Error(), "malformed MIME header line") {
		t.Fatalf("err = %v, want malformed MIME header line", err)
	}
}

func TestTransportLenientResponseHeaders(t *testing.T) {
	resp, err := getRaw(t, &http.Transport{LenientResponseHeaders: true}, rawServer(t, issue150Response))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(body) != "ok" || resp.Header.Get("X-Mixed-Case") != "b" {
		t.Errorf("status %d, body %q, header %v", resp.StatusCode, body, resp.Header)
	}
	if resp.RawHeaders != nil {
		t.Errorf("RawHeaders = %v without capture", resp.RawHeaders)
	}
}

func TestTransportCaptureRawResponseHeadersHTTP1(t *testing.T) {
	resp, err := getRaw(t, &http.Transport{LenientResponseHeaders: true, CaptureRawResponseHeaders: true}, rawServer(t, issue150Response))
	if err != nil {
		t.Fatal(err)
	}
	want := []http.RawHeader{
		{Name: "x-lower", Value: "a"},
		{Name: "X-Mixed-Case", Value: "b"},
		{Name: "Content-Length", Value: "2"},
		{Name: "Connection", Value: "close"},
	}
	if !reflect.DeepEqual(resp.RawHeaders, want) {
		t.Errorf("RawHeaders = %v, want %v", resp.RawHeaders, want)
	}
}
