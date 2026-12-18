# fhttp

Fork of Go's `net/http` for `github.com/bogdanfinn/tls-client`, with control over header order, pseudo header
order and the HTTP/2 fingerprint (settings, window update, priority frames). Module `github.com/bogdanfinn/fhttp`,
default branch `master`, tags `vX.Y.Z`.

Depends on `github.com/bogdanfinn/utls`; `quic-go-utls`, `websocket` and `tls-client` depend on it. For local work,
uncomment the `replace` directive for `utls` at the bottom of `go.mod`; comment it out again before a release.

## Layout

- Root: `net/http` client and server. Header order through the magic keys `HeaderOrderKey` and `PHeaderOrderKey`
  (`header.go`).
- `http2/`: HTTP/2 transport with fingerprint control
- `cookiejar/`, `httptest/`, `httputil/`, `httptrace/`: forks of the standard library packages

## Rules

- Keep the diff against Go's `net/http` minimal and in standard library style.
- Changes to header handling or `http2/` can alter the fingerprint of every profile in `tls-client`.
- Commands: `go build ./... && go vet ./...`, tests per package with `go test ./<pkg> -run <Test>`. CI
  (`.github/workflows/test.yml`) runs the tests.
