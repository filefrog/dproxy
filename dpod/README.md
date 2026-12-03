dpod — dproxy Proof of Deployment
=================================

A cheerful, lightweight workload you stand up behind [dproxy](../README.md)
to prove the edge is wired up end to end — before you point a real app at it.

It is dproxy's answer to Cloud Foundry's `cf-env`: deploy it with nothing but
the two routing labels, load the page, and it reports back exactly what it saw
on the way in — the route that matched, the TLS that terminated at the edge,
the forwarded headers, and which upstream container actually answered. If the
page lights up green, the plumbing holds.

Stylistically it is the cheerful twin of the `502` console: same phosphor-green
CRT, same scanlines and monospace — but where the 502 robot is broken and
apologetic, dpod's robot is upright and reporting a clean bill of health.

What it checks
--------------

Everything dpod reports is derived from the actual request, so it is a real
proof, not a mock. On load it runs a short power-on self-test:

| Check | Passes when | Proves |
|-------|-------------|--------|
| `route resolved`   | `Host` is a hostname, not a bare IP | dproxy matched a named route |
| `tls terminated`   | `X-Forwarded-Proto: https`          | the wildcard cert terminated TLS at the edge |
| `forwarded-for`    | `X-Forwarded-For` present           | the proxy preserved the client IP |
| `real-ip`          | `X-Real-IP` present                 | `proxy.defaults` header pass-through is in place |
| `upstream answered`| always (dpod responded)             | the container is reachable from the proxy |

A missing signal is an **amber warning**, not a hard failure — reaching dpod by
raw IP (bypassing the proxy) still renders, it just reports which edge signals
it did not see. The self-test then settles into a full console readout: the
robot, a random cheerful greeting, the environment grid, and the request
headers exactly as received.

Deploy behind dproxy
--------------------

With `DPROXY_DOMAIN=example.com` set on your dproxy, the short route name
expands to `dpod.example.com`:

```sh
docker run -d --name dpod \
  --label com.huntprod.docker.route=dpod \
  --label com.huntprod.docker.port=8080 \
  -p 127.0.0.1:8080:8080 \
  filefrog/dpod:4
```

Then open `https://dpod.example.com`. Optionally set `DPOD_IMAGE` so the
readout can name the image it is running from:

```sh
  -e DPOD_IMAGE=filefrog/dpod:4 \
```

Endpoints
---------

| Path         | What |
|--------------|------|
| `/`          | the self-test + console page |
| `/dpod.json` | the proof as JSON — derived from *your* request's headers |
| `/healthz`   | plain `ok`, for container health checks |

Configuration
-------------

| Env var       | Default   | Effect |
|---------------|-----------|--------|
| `DPOD_LISTEN` | `:8080`   | listen address; the port is also shown as the upstream |
| `DPOD_IMAGE`  | *(unset)* | image name to display in the readout |

Build & run locally
--------------------

The web assets are embedded in the binary (`go:embed`), so the final image is a
single static file on `scratch`.

```sh
make build                 # -> ./dpod  (static, assets embedded)
make run PORT=8080         # serve locally on :8080
make image VERSION=4       # docker build -> filefrog/dpod:4
make push  VERSION=4       # build + push :4 and :latest

# ...or from the repo root, build dpod alongside dproxy:
make -C .. build           # builds filefrog/dproxy:4 and filefrog/dpod:4
```

To simulate the dproxy edge against a locally-running dpod:

```sh
curl -s \
  -H 'Host: dpod.example.com' \
  -H 'X-Forwarded-For: 203.0.113.42' \
  -H 'X-Forwarded-Proto: https' \
  -H 'X-Real-IP: 203.0.113.42' \
  http://127.0.0.1:8080/dpod.json
```
