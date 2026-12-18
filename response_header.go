package http

import (
	"bytes"
	"errors"
	"fmt"
	"net/textproto"
	"strings"

	"golang.org/x/net/http/httpguts"
)

// RawHeader is one response header field as it arrived on the wire.
type RawHeader struct {
	Name  string
	Value string
}

// readHeaderOpts selects how an HTTP/1.x response header is read.
// The zero value reads it exactly as net/textproto does.
type readHeaderOpts struct {
	// lenient skips header lines net/textproto rejects as malformed
	// instead of failing the response.
	lenient bool
	// capture records the fields in Response.RawHeaders.
	capture bool
}

// readResponseHeader reads the header block of a response. With zero opts it
// is tp.ReadMIMEHeader. Otherwise it follows the same rules, and returns the
// same errors, as net/textproto's readMIMEHeader, except that with lenient set
// malformed lines are dropped.
func readResponseHeader(tp *textproto.Reader, opts readHeaderOpts) (Header, []RawHeader, error) {
	if opts == (readHeaderOpts{}) {
		h, err := tp.ReadMIMEHeader()
		return Header(h), nil, err
	}

	h := Header{}
	var raw []RawHeader
	if opts.capture {
		raw = []RawHeader{}
	}

	// A header block may not start with a continuation line.
	for {
		buf, err := tp.R.Peek(1)
		if err != nil || (buf[0] != ' ' && buf[0] != '\t') {
			break
		}
		line, err := tp.ReadLine()
		if err != nil {
			return h, raw, err
		}
		if !opts.lenient {
			const errorLimit = 80 // as in net/textproto
			if len(line) > errorLimit {
				return h, raw, errMessageTooLarge
			}
			return h, raw, textproto.ProtocolError(fmt.Sprintf("malformed MIME header initial line: %q", line))
		}
	}

	for {
		first, kv, err := readContinuedHeaderLine(tp)
		if err != nil {
			return h, raw, err
		}
		if first == "" {
			return h, raw, nil
		}

		if !strings.Contains(first, ":") {
			if opts.lenient {
				continue
			}
			return h, raw, textproto.ProtocolError(fmt.Sprintf("malformed MIME header: missing colon: %q", first))
		}

		k, v, _ := bytes.Cut([]byte(kv), []byte(":"))
		if !validRawHeaderKey(k) || !validRawHeaderValue(v) {
			if opts.lenient {
				continue
			}
			return h, raw, textproto.ProtocolError(fmt.Sprintf("malformed MIME header line: %q", kv))
		}

		value := string(bytes.TrimLeft(v, " \t"))
		key := textproto.CanonicalMIMEHeaderKey(string(k))
		h[key] = append(h[key], value)
		if opts.capture {
			raw = append(raw, RawHeader{Name: string(k), Value: value})
		}
	}
}

var errMessageTooLarge = errors.New("message too large")

// readContinuedHeaderLine reads one header field, joining continuation lines
// with a single space, like net/textproto. first is the first physical line
// as read, which net/textproto checks for the colon; kv is the joined,
// trimmed field. Both are empty at the blank line ending the block.
func readContinuedHeaderLine(tp *textproto.Reader) (first, kv string, err error) {
	first, err = tp.ReadLine()
	if err != nil || first == "" {
		return first, "", err
	}

	var b strings.Builder
	b.WriteString(strings.Trim(first, " \t"))
	for {
		buf, err := tp.R.Peek(1)
		if err != nil || (buf[0] != ' ' && buf[0] != '\t') {
			break
		}
		next, err := tp.ReadLine()
		if err != nil {
			return first, "", err
		}
		b.WriteByte(' ')
		b.WriteString(strings.Trim(next, " \t"))
	}
	return first, b.String(), nil
}

// validRawHeaderKey reports whether net/textproto accepts k as a header name:
// non-empty, made of token characters and spaces.
func validRawHeaderKey(k []byte) bool {
	if len(k) == 0 {
		return false
	}
	for _, c := range k {
		if c != ' ' && (c >= 0x80 || !httpguts.IsTokenRune(rune(c))) {
			return false
		}
	}
	return true
}

// validRawHeaderValue reports whether every byte of v is allowed in a header
// value by net/textproto: HTAB, SP, visible ASCII and obs-text (0x80-0xff).
func validRawHeaderValue(v []byte) bool {
	for _, c := range v {
		if c != '\t' && (c < 0x20 || c == 0x7f) {
			return false
		}
	}
	return true
}
