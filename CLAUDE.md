# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

```bash
go build ./cmd/curl_proxy   # build the binary (./curl_proxy at repo root, gitignored)
go vet ./...                # vet all packages
gofmt -l .                  # list unformatted files; gofmt -w . to fix
go mod tidy                 # sync dependencies
```

There is no test suite. Tests must not call AWS (see "Testing constraint").

### Toolchain

`go.mod` requires `go 1.24` (floor set by the AWS SDK). If the host `go` is older, pin an
installed newer toolchain for every command, e.g. `GOTOOLCHAIN=go1.26.11 go build ./...`;
otherwise the build tries to fetch an exact `go1.24` toolchain that may be unavailable offline.
Do not add a `toolchain` directive to `go.mod` — it stays at the `1.24` minimum so
`go install github.com/r9Mody/curl_proxy/cmd/curl_proxy@latest` remains portable.

## Architecture

`curl_proxy` is a curl-compatible HTTP client that tunnels every request through an AWS API
Gateway so the target server sees the gateway's IPs instead of the client's (the "fireprox"
pattern). `main` orchestrates; all logic lives in `internal/`.

**Request lifecycle** (`cmd/curl_proxy/main.go` → `internal/cli`):
1. `cli.Parse` builds `Options` from curl-style args.
2. Bootstrap ordering is deliberate and load-bearing — do not reorder:
   `--help`/`--version` → **no-URL guard** → config load/bootstrap → STS validation → run.
   A missing URL must exit *before* any config file is created; a first run with a URL must
   create the `0600` template and exit *without* sending a request.
3. `cli.Runner.Run` resolves method/body/headers, asks the gateway `Manager` for an invoke-URL
   base per origin, builds the invoke URL, and sends via a stdlib `http.Client` with redirects
   handled manually (each hop re-resolves its origin's gateway).

**Gateway model** (`internal/gateway`): one API Gateway REST API per `scheme://host` origin,
with a root `/` resource and a greedy `{proxy+}` resource, both ANY-method with HTTP_PROXY
integrations pointing at the origin, deployed to a stage named `proxy`. Created gateways are
cached in `state.json` keyed by `region|origin` and reused; a gateway is created only when none
is stored. Invoke URL: `https://{api-id}.execute-api.{region}.amazonaws.com/{stage}/{path}?{query}`.

**Credentials** (`internal/awsx`): built from **static credentials only** via
`credentials.NewStaticCredentialsProvider`. This is intentional — never switch to
`config.LoadDefaultConfig`, because env vars and `~/.aws` must be ignored. Credentials are
always validated with STS `GetCallerIdentity` before any gateway or target call.

**Config & state** (`internal/config`, `internal/state`): both live in `~/.config/curl_proxy/`
(`config.yaml`, `state.json`), written `0600`/`0700`. These paths and the YAML schema are a
fixed contract — do not relocate or restructure them.

## Conventions

- **curl compatibility is the spec.** Flag names and semantics mirror curl: short-flag clusters
  (`-sS`), inline values (`-XGET`), `--flag=value`, repeatable `-H`/`-d`, `@file`/`@-` data,
  and curl's redirect method-rewriting rules (301/302/303 drop the body and become GET on
  non-GET/HEAD; 307/308 preserve). Match curl when adding behavior.
- **Never print secrets** (access key, secret key, `-u` password / Authorization value) even
  under `-v`; `run.go` redacts the Authorization header in verbose logs.
- **API Gateway's 29s integration timeout** is surfaced explicitly: timeout errors call it out
  (`gatewayTimeout` in `run.go`).
- Hop-by-hop headers (and `Host`) are stripped before forwarding so the gateway sets Host.

## Testing constraint

Do not run the binary against a real URL and do not write tests that call AWS — the maintainer
verifies manually with their own AWS account. Keep `go vet`, `gofmt`, and `go build` green.
