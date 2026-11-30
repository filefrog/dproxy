dproxy - Docker Proxy
=====================

dproxy is an nginx-based reverse proxy for a single Docker host.
Containers opt in by setting labels; dproxy picks them up automatically
and reconfigures nginx within a second of each container start or stop.
TLS is handled by a single wildcard certificate.

How it works
------------

A single container runs nginx and a Python supervisor. The supervisor
mounts the Docker socket read-only and streams `docker events`. When a
labeled container starts or stops it rewrites the nginx config and sends
nginx a reload signal. nginx is babysit by the supervisor and restarted
automatically if it exits.

Route discovery is event-driven — no polling loop, no cron job, no
external script.

Installation
------------

Pull the image and extract the controller script:

```sh
docker pull filefrog/dproxy
docker run --rm filefrog/dproxy cat /usr/local/bin/dproxy > dproxy
chmod +x dproxy
```

Then obtain a wildcard TLS certificate for your domain (Let's Encrypt
DNS-01 challenge works well) and start dproxy:

```sh
DPROXY_DOMAIN=example.com \
  ./dproxy start
```

`dproxy start` looks for `dproxy.cert` and `dproxy.key` in the current
directory by default (override with `DPROXY_CERT` / `DPROXY_KEY`).

Routing
-------

To route traffic to a container, set two labels on it:

| Label | Value |
|-------|-------|
| `com.huntprod.docker.route` | hostname to match (e.g. `myapp.example.com`) |
| `com.huntprod.docker.port`  | host loopback port the container listens on |

With `DPROXY_DOMAIN=example.com` set, short names expand automatically:

```sh
docker run \
  --label com.huntprod.docker.route=myapp \
  --label com.huntprod.docker.port=3000 \
  -p 127.0.0.1:3000:3000 \
  myimage
```

…routes `https://myapp.example.com` to `127.0.0.1:3000`.

Additional labels:

| Label | Effect |
|-------|--------|
| `com.huntprod.docker.host` | upstream host (default `127.0.0.1`) |
| `com.huntprod.docker.timeout` | `proxy_read_timeout` and `proxy_send_timeout` in seconds |
| `com.huntprod.docker.header.X-Foo` | add response header `X-Foo` |

Use `timeout` for routes that do slow work — AI inference, report generation, long-polling:

```sh
docker run \
  --label com.huntprod.docker.route=myapp \
  --label com.huntprod.docker.port=8000 \
  --label com.huntprod.docker.timeout=300 \
  -p 127.0.0.1:8000:8000 \
  myimage
```

Static pass-through routes
--------------------------

Not every route is a labeled container on this box. Sometimes you need to send
a hostname to an arbitrary endpoint — another machine, an appliance, a service
on a port that no dproxy-managed container owns. Rather than parking labels on a
do-nothing container, declare these routes in a file.

dproxy reads a `routes.d/` directory (created next to `./dproxy` and bind-mounted
read-only into the container). Every `*.routes` file in it is a whitespace table,
one route per line:

```
# routes.d/external.routes
# HOSTNAME            BACKEND             [key=value ...]
grafana.example.com   10.0.0.5:3000
git.lab.net           192.168.1.10:3000   cert=lab.net timeout=120
api.vendor.io         api.internal:8443   scheme=https sni=api.internal verify=on host_header=api.internal
```

- **HOSTNAME** — the public name clients connect to. Short names (no dot) expand
  to `name.$DPROXY_DOMAIN`, exactly like a container's `route` label.
- **BACKEND** — `host:port` of the upstream, on- or off-box. The port is required.
- Remaining **key=value** options:

  | Key | Effect |
  |-----|--------|
  | `cert=NAME` | cert directory name in `DPROXY_CERTS_DIR` mode (see below) |
  | `timeout=SECONDS` | `proxy_read_timeout` / `proxy_send_timeout` |
  | `scheme=https` | proxy to an HTTPS upstream (default `http`) |
  | `sni=NAME` | SNI / `proxy_ssl_name` for an HTTPS upstream (default: the backend host) |
  | `verify=on` | verify the upstream's certificate (default `off`) |
  | `host_header=VALUE` | override the `Host:` sent upstream (default: the client's `$host`) |
  | `header.X-Foo=bar` | add response header `X-Foo` |

Blank lines and `#` comments are ignored; a malformed line is logged and skipped.
Static routes flow through the same upstream pooling, health checks, status, and
control files as container routes — they just come from a different source.

**Managing routes from the CLI:**

```sh
./dproxy route add grafana.example.com 10.0.0.5:3000 cert=example.com
./dproxy route add api.example.com  api.internal:8443 scheme=https sni=api.internal
./dproxy route ls          # list the live static routes
./dproxy route rm grafana.example.com
```

`route add`/`rm` edit `routes.d/managed.routes` and reconfigure immediately.
Hand-maintained `*.routes` files sit alongside it and are picked up automatically
within a couple of seconds of being edited (or instantly with `./dproxy check`).

**Certificates for static routes.** TLS termination works exactly as it does for
containers. A route under your wildcard (`anything.example.com` when you hold
`*.example.com`) needs nothing extra. For a hostname *outside* your wildcard, run
[multi-domain mode](#multi-domain-certificates-dproxy_certs_dir) — drop a
`CERTS_DIR/<domain>/acme.env`, then reference it with `cert=<domain>`.

**HTTPS upstreams.** `scheme=https` proxies to a backend that itself speaks TLS.
dproxy sends SNI (`sni=`, defaulting to the backend host — set it explicitly when
the backend is an IP) and, by default, does **not** verify the upstream
certificate (`verify=off`), which suits self-signed or internal endpoints. Set
`verify=on` to enforce validation against the system CA bundle. When the backend
virtual-hosts on its own name, `host_header=` sets the `Host:` it receives.

Automatic certificates (ACME / Let's Encrypt)
---------------------------------------------

dproxy can obtain and renew a wildcard certificate automatically using
[acme.sh](https://acme.sh) and a DNS-01 challenge. This requires no
port 80 access and works behind firewalls.

**Setup:**

1. Create `acme.env` in the directory where you run `./dproxy start`
   and put your DNS provider credentials in it:

   ```sh
   # Cloudflare example
   CF_Token=your-api-token
   CF_Account_ID=your-account-id
   ```

   `acme.env` is gitignored. See the
   [acme.sh DNS API docs](https://github.com/acmesh-official/acme.sh/wiki/dnsapi)
   for the full list of providers and their required variables.

2. Start with ACME enabled:

   ```sh
   DPROXY_ACME_DOMAIN=example.com \
   DPROXY_ACME_PROVIDER=cf \
   DPROXY_ACME_EMAIL=you@example.com \
     ./dproxy start
   ```

   On first run the supervisor obtains `*.example.com` from Let's Encrypt
   before starting nginx. Certificate state is stored in `./acme/`
   (gitignored, persists across container restarts). Renewal runs every
   12 hours; nginx is reloaded automatically when a cert is renewed.

   `DPROXY_CERT` / `DPROXY_KEY` are not needed in ACME mode.

**Running the image directly (without the `./dproxy` wrapper):**

The `DPROXY_ACME_*` variables above are read by the `./dproxy` launcher,
which translates them into the environment the container actually consumes
and wires up the rest of the run. If you start the image yourself (plain
`docker run`, Compose, etc.) you set those container-level variables
directly — they are the *unprefixed* names, and you must also mount the
state volume, point `TLS_CERT` / `TLS_KEY` at the issued cert, and pass the
DNS credentials into the container's environment:

```sh
docker run -d --restart=always --name dproxy \
  -v /var/run/docker.sock:/var/run/docker.sock:ro \
  -v "$PWD/acme:/var/lib/acme" \
  --env-file acme.env \
  -e ACME_DOMAIN=example.com \
  -e ACME_PROVIDER=cf \
  -e ACME_EMAIL=you@example.com \
  -e TLS_CERT=/var/lib/acme/live/wildcard.crt \
  -e TLS_KEY=/var/lib/acme/live/wildcard.key \
  -p 80:80 -p 443:443 \
  filefrog/dproxy
```

The launcher does the `DPROXY_ACME_*` → `ACME_*` mapping for you:

| Launcher variable | Container variable |
|-------------------|--------------------|
| `DPROXY_ACME_DOMAIN`   | `ACME_DOMAIN`   |
| `DPROXY_ACME_PROVIDER` | `ACME_PROVIDER` |
| `DPROXY_ACME_EMAIL`    | `ACME_EMAIL`    |
| `DPROXY_ACME_CA`       | `ACME_CA`       |

The DNS-provider credentials (`CF_Token`, etc.) are read from the
container's environment either way — the launcher injects `acme.env` with
`--env-file`, so running directly you pass `--env-file acme.env` yourself
(or set the individual `CF_*` variables with `-e`).

Multi-domain certificates (DPROXY_CERTS_DIR)
--------------------------------------------

When you need to proxy traffic for several unrelated domains — each with its
own wildcard certificate — use `DPROXY_CERTS_DIR` instead of `DPROXY_ACME_DOMAIN`.
Each domain gets a subdirectory containing its own ACME credentials and certificate
files. dproxy issues, renews, and installs all certificates automatically; nginx is
reloaded only when a cert actually changes.

**Directory layout:**

```
certs/
  example.com/
    acme.env        # ACME_PROVIDER + DNS credentials (required)
    wildcard.crt    # written here after first issuance
    wildcard.key
    acme/           # acme.sh state dir (created automatically)
  another-domain.net/
    acme.env
    wildcard.crt
    wildcard.key
    acme/
```

**`acme.env` format** (one `KEY=value` per line, comments with `#`):

```sh
ACME_PROVIDER=cf
CF_Token=your-api-token
CF_Account_ID=your-account-id
# Optional overrides:
# ACME_EMAIL=ops@example.com
# ACME_CA=letsencrypt
```

**Starting dproxy in multi-cert mode:**

```sh
DPROXY_CERTS_DIR=/path/to/certs \
DPROXY_DEFAULT_CERT=example.com \
DPROXY_ACME_EMAIL=ops@example.com \
  ./dproxy start
```

On startup, dproxy scans the directory and issues any missing certificates before
nginx accepts traffic. Renewal runs every 12 hours.

**Routing containers to a specific cert:**

Add a `certificate` label whose value is the subdirectory name:

```sh
docker run -d \
  --label com.huntprod.docker.route=app.another-domain.net \
  --label com.huntprod.docker.port=3000 \
  --label com.huntprod.docker.certificate=another-domain.net \
  myimage
```

Routes without a `certificate` label fall back to `DPROXY_DEFAULT_CERT`.
If neither is set, the route is skipped with a warning until a cert is available.

**Adding a new domain at runtime:**

Create a new subdirectory with an `acme.env` file, then run:

```sh
./dproxy certs
```

This triggers an immediate scan + certificate issuance + nginx reconfigure — no
restart required. You can also wait for the next automatic renewal cycle (≤ 12 h).

**Checking certificate status:**

```sh
./dproxy status
```

The output includes an expiry date for every cert directory found.

`DPROXY_CERTS_DIR` and `DPROXY_ACME_DOMAIN` are mutually exclusive — pick one
mode per dproxy instance.

### DNS provider reference

For each provider: create `acme.env` with the listed variables, then
pass the slug as `DPROXY_ACME_PROVIDER`.

---

**Cloudflare** — `DPROXY_ACME_PROVIDER=cf`

Create an API token with *Zone → DNS → Edit* permission scoped to your
zone. Account ID is visible on the Cloudflare dashboard sidebar.

```sh
CF_Token=your-api-token
CF_Account_ID=your-account-id
```

---

**AWS Route 53** — `DPROXY_ACME_PROVIDER=aws`

The IAM user or role needs `route53:ListHostedZones`,
`route53:GetChange`, and `route53:ChangeResourceRecordSets`.

```sh
AWS_ACCESS_KEY_ID=AKIA...
AWS_SECRET_ACCESS_KEY=...
```

If dproxy runs on an EC2 instance or ECS task with an instance/task
role that already has those permissions, leave both variables out of
`acme.env` — the AWS SDK will pick up the role automatically.

---

**DigitalOcean** — `DPROXY_ACME_PROVIDER=dgon`

Generate a personal access token with *Write* scope at
**API → Tokens**.

```sh
DO_API_KEY=your-personal-access-token
```

---

**Linode / Akamai Cloud** — `DPROXY_ACME_PROVIDER=linode_v4`

Generate a personal access token with **Read/Write** access on the
*Domain* resource. The older `linode` slug (v3 API) is retired.

```sh
LINODE_V4_API_KEY=your-personal-access-token
```

---

**Vultr** — `DPROXY_ACME_PROVIDER=vultr`

Generate an API key at **Account → API**.

```sh
VULTR_API_KEY=your-api-key
```

---

**Porkbun** — `DPROXY_ACME_PROVIDER=porkbun`

Enable API access for the domain in the Porkbun dashboard, then
generate an API key pair under **Account → API Keys**.

```sh
PORKBUN_API_KEY=pk1_...
PORKBUN_SECRET_API_KEY=sk1_...
```

---

**Namecheap** — `DPROXY_ACME_PROVIDER=namecheap`

Enable API access in **Profile → Tools → Namecheap API Access** and
whitelist your server's public IP. `NAMECHEAP_SOURCEIP` must match the
whitelisted IP.

```sh
NAMECHEAP_API_KEY=your-api-key
NAMECHEAP_API_USERNAME=your-username
NAMECHEAP_SOURCEIP=1.2.3.4
```

---

**GoDaddy** — `DPROXY_ACME_PROVIDER=gd`

Generate a production API key at **developer.godaddy.com**.

```sh
GD_Key=your-api-key
GD_Secret=your-api-secret
```

---

**Gandi** — `DPROXY_ACME_PROVIDER=gandi_livedns`

Generate a personal access token at **Account → Security**.

```sh
GANDI_LIVEDNS_TOKEN=your-personal-access-token
```

---

**Azure DNS** — `DPROXY_ACME_PROVIDER=azure`

Create a service principal with the *DNS Zone Contributor* role on
your DNS zone, then gather the four values below from the app
registration.

```sh
AZUREDNS_SUBSCRIPTIONID=xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx
AZUREDNS_TENANTID=xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx
AZUREDNS_APPID=xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx
AZUREDNS_CLIENTSECRET=your-client-secret
```

---

**Google Cloud DNS** — `DPROXY_ACME_PROVIDER=gcloud`

Create a service account with the *DNS Administrator* role, download
a JSON key, and base64-encode it. Alternatively, if dproxy runs on a
GCE instance with the *Cloud DNS Admin* scope, no key file is needed.

```sh
CLOUDSDK_ACTIVE_CONFIG_NAME=your-gcloud-config   # or use the JSON key path approach
```

See [acme.sh Google Cloud DNS docs](https://github.com/acmesh-official/acme.sh/wiki/dnsapi#dns_gcloud)
for the full key-file setup.

---

For providers not listed here, consult the
[acme.sh DNS API wiki](https://github.com/acmesh-official/acme.sh/wiki/dnsapi).
The pattern is always the same: find your provider's slug and required
variables, put the variables in `acme.env`, and pass the slug as
`DPROXY_ACME_PROVIDER`.

Environment variables
---------------------

Set these before calling `./dproxy start`:

| Variable | Default | Purpose |
|----------|---------|---------|
| `DPROXY_NAME` | `dproxy` | Container name; set to run multiple instances |
| `DPROXY_HTTP_PORT` | `80` | HTTP listen port |
| `DPROXY_HTTPS_PORT` | `443` | HTTPS listen port |
| `DPROXY_NETWORK` | `host` | `host` or `bridge` |
| `DPROXY_BACKEND_HOST` | `127.0.0.1` / `host.docker.internal` | Default upstream host |
| `DPROXY_IPV6` | `on` | Add `[::]:PORT` listen directives for dual-stack; set to `off` if IPv6 is unavailable |
| `DPROXY_BIND_ADDR` | _(unset)_ | Bind nginx to this IP only (e.g. `35.1.1.1`). In bridge mode, prefixes Docker `-p` flags. Unset = all interfaces. |
| `DPROXY_CERT` | `./dproxy.cert` | Path to TLS certificate (manual mode) |
| `DPROXY_KEY` | `./dproxy.key` | Path to TLS private key (manual mode) |
| `DPROXY_ACME_DOMAIN` | _(unset)_ | Enable ACME; issues `*.DOMAIN` automatically |
| `DPROXY_ACME_PROVIDER` | _(unset)_ | DNS provider slug (e.g. `cf`, `aws`, `dgon`) |
| `DPROXY_ACME_EMAIL` | _(unset)_ | Account email for expiry notifications |
| `DPROXY_ACME_CA` | `letsencrypt` | ACME certificate authority |
| `DPROXY_ACME_DEBUG` | _(unset)_ | Troubleshoot issuance: `2` runs acme.sh with `--debug 2` (shows the DNS plugin's API calls) `--log`; a trace is also written to `./acme/acme.sh.log`. Container variable: `ACME_DEBUG`. |
| `DPROXY_CERTS_DIR` | _(unset)_ | Multi-domain mode: path to directory of per-domain cert dirs |
| `DPROXY_DEFAULT_CERT` | _(unset)_ | Default cert dir name used for routes without a `certificate` label |
| `DPROXY_DOMAIN` | _(unset)_ | Root domain for short-name label expansion |
| `DPROXY_PREFIX` | `com.huntprod.docker` | Docker label prefix |
| `DPROXY_RECONCILE_INTERVAL` | `60` | Seconds between safety-net route reconciles. A background loop re-scans running containers on this interval and corrects nginx if a Docker event was ever missed (dropped event stream, or the boot-time race where containers start before the proxy is watching). If a reconcile ever has to apply a change, it is logged loudly with the current uptime. |
| `DPROXY_ROUTES_DIR` | `./routes.d` | Host directory of static pass-through route tables, bind-mounted read-only into the container |
| `DPROXY_IMAGE` | `filefrog/dproxy` | Image to use |

Running a test instance
-----------------------

To run a second dproxy alongside production — different port, different
label prefix, different domain:

```sh
DPROXY_NAME=dproxy-test \
DPROXY_HTTP_PORT=8080 \
DPROXY_HTTPS_PORT=8443 \
DPROXY_PREFIX=test.docker \
DPROXY_DOMAIN=test.example.com \
DPROXY_CERT=./test.cert \
DPROXY_KEY=./test.key \
  ./dproxy start
```

Containers opt in to the test instance with `test.docker.route` /
`test.docker.port` labels and are completely invisible to the production
proxy.

The `./test` script in this repo does exactly this with a self-signed
wildcard cert generated on first run.

When you want both instances on ports 80/443 but bound to different IP
addresses on a multi-homed host, use `DPROXY_BIND_ADDR` instead:

```sh
# Instance A — public interface
DPROXY_NAME=dproxy-pub \
DPROXY_BIND_ADDR=35.1.1.1 \
DPROXY_PREFIX=pub.docker \
  ./dproxy start

# Instance B — internal interface
DPROXY_NAME=dproxy-int \
DPROXY_BIND_ADDR=10.2.2.2 \
DPROXY_PREFIX=int.docker \
  ./dproxy start
```

### One dproxy per IP, all on 80/443

On a host with several public IPv4 addresses, or a routed IPv6 /64, you can run a
separate dproxy for each address — every one on the standard 80/443 — and point
each hostname's DNS at a single IP. There's no conflict: with `DPROXY_BIND_ADDR`
set, every `listen` line nginx emits is pinned to that one address
(`listen 203.0.113.10:443 ssl …;`), and the kernel happily lets two sockets share
a port as long as each is bound to a distinct, specific, non-wildcard address.

Four rules make this safe:

- **Every instance must set `DPROXY_BIND_ADDR`.** With no bind address, dproxy
  listens on the *wildcard* (`listen 80;` / `[::]:80`), which collides with every
  other instance on that port. It's all-or-nothing — one unpinned instance grabs
  the wildcard and the rest fail to bind.
- **Unique `DPROXY_NAME` per instance** (it's the container name).
- **Run each from its own working directory.** `acme/`, `routes.d/`, and
  `proxy.defaults` are all relative to the directory you launch from, so a
  per-instance directory keeps ACME state, static routes, and proxy tunables
  independent.
- **Pick a label-prefix strategy.** All instances watch the same Docker socket and
  match containers by label. With a shared `DPROXY_PREFIX` every instance
  configures every labeled container (harmless if DNS only steers traffic to one
  IP, but the route exists on all of them). Give each instance a distinct
  `DPROXY_PREFIX` to partition which containers belong to which IP.

The read-only Docker socket is fine with multiple readers, and all instances reach
the same `127.0.0.1:PORT` backends without contention.

**IPv6 specifics.** When `DPROXY_BIND_ADDR` is set, dproxy binds exactly one
address of one family — there is no dual-stack `listen` line, so `DPROXY_IPV6` has
no effect. A v6-bound instance serves only v6 (and a v4-bound one only v4), which
suits pointing each hostname at a single A *or* AAAA record. Brackets are added
for you, so pass the bare address:

```sh
DPROXY_NAME=dproxy-v6 \
DPROXY_BIND_ADDR=2001:db8:abcd::10 \
DPROXY_PREFIX=v6.docker \
  ./dproxy start
```

The only extra work is on the host: nginx can bind an address only if the host
can. Assign the specific addresses to an interface, or — for a routed /64, so you
don't enumerate thousands of addresses — use AnyIP to make the whole block
locally bindable:

```sh
ip -6 route add local 2001:db8:abcd::/64 dev lo
```

After that the host binds any address in the range, and each instance just pins
the one it should answer on.

(If you ever need one hostname served on *both* its A and AAAA records, run two
instances — one bound to the v4, one to the v6 — sharing a `DPROXY_PREFIX` so both
configure the same routes.)

Staging on nonstandard ports (legacy-host rollout)
--------------------------------------------------

A common migration: a host already runs an older proxy bound to 80/443, and you
want to roll dproxy onto that box, prove that certificate renewal, routing
labels, and every backend wire up correctly, and only *then* do a clean
port-swap cut-over. Stage dproxy on a nonstandard pair (e.g. 8080/8443) next to
the incumbent, validate end to end, and swap when you're confident.

**Why a nonstandard pair routes just as well as 80/443:**

- **Everything but the public listen ports is port-agnostic.** `DPROXY_HTTP_PORT`
  / `DPROXY_HTTPS_PORT` drive only nginx's `listen` directives. Route discovery
  (the Docker socket + `docker events`), `server_name` matching (on Host/SNI),
  upstream pools, health checks, and per-route certs don't know or care what port
  the edge listens on.
- **The HTTP→HTTPS redirect carries the custom port automatically.** On a
  nonstandard HTTPS port the redirect target becomes
  `https://$host:8443$request_uri`, so `http://app.example.com:8080/x` lands on
  `https://app.example.com:8443/x` — no truncated `Location`, no broken rewrite.
  And the `:PORT` suffix is emitted *only* while the HTTPS port isn't 443, so when
  you cut back to the standard port it disappears on its own — the cut-over needs
  no config edit.
- **Certificate issuance and renewal never touch 80/443.** dproxy uses the ACME
  DNS-01 challenge (see [Automatic certificates](#automatic-certificates-acme--lets-encrypt)),
  which proves control through DNS TXT records, not an inbound HTTP challenge. The
  legacy proxy can keep 80/443 for the entire validation window while dproxy
  issues and renews real certs on the side.

**1. Start the staged instance.** Give it a distinct `DPROXY_NAME` so it can't
collide with the incumbent (essential if that's also a dproxy), and point the
listen ports at the nonstandard pair:

```sh
DPROXY_NAME=dproxy-stage \
DPROXY_HTTP_PORT=8080 \
DPROXY_HTTPS_PORT=8443 \
DPROXY_DOMAIN=example.com \
DPROXY_ACME_DOMAIN=example.com \
DPROXY_ACME_PROVIDER=cf \
DPROXY_ACME_EMAIL=ops@example.com \
  ./dproxy start
```

(with `acme.env` holding the DNS credentials, as in the ACME section). The
startup port-in-use check keys off the ports you chose, so it won't false-alarm
on the incumbent's 80/443.

**2. Validate end to end** — because you're off the default ports, put the port
in your test URLs:

```sh
# cert presentation + SNI + routing, in one shot:
curl -vk --resolve app.example.com:8443:127.0.0.1 https://app.example.com:8443/

# redirect correctness — expect 301 to https://app.example.com:8443/… :
curl -sI --resolve app.example.com:8080:127.0.0.1 http://app.example.com:8080/

./dproxy-stage status   # routes + per-cert expiry + recent events
./dproxy-stage nginx    # full nginx -T dump to eyeball the generated config
```

Confirm the routes you expect are present, every cert shows a real expiry, and
backends answer through the proxy. Any backend that generates **absolute** URLs
or redirects of its own may emit `:443`/portless links while you're on 8443 —
that's the app hardcoding the canonical port, not dproxy; those resolve
themselves at cut-over, but note which apps do it so the final check isn't a
surprise.

**3. Cut over.** Once the incumbent is stopped and 80/443 are free, restart
dproxy without the port overrides (or set them explicitly to 80/443):

```sh
./dproxy-stage stop
DPROXY_HTTP_PORT=80 DPROXY_HTTPS_PORT=443 \
DPROXY_DOMAIN=example.com DPROXY_ACME_DOMAIN=example.com \
DPROXY_ACME_PROVIDER=cf DPROXY_ACME_EMAIL=ops@example.com \
  ./dproxy start   # drop DPROXY_NAME here if this is now the primary instance
```

The already-issued certs in `./acme/` (or `DPROXY_CERTS_DIR`) carry straight
over — no reissue — and because the redirect drops its `:PORT` suffix at 443 the
routing config is correct with zero label or cert changes.

### Fleet-deployed backends

If this host runs its apps with fleet (the git-native Compose deployer), the
staging flow needs nothing extra on the app side. Fleet stamps each public
service with the very `com.huntprod.docker.route` / `com.huntprod.docker.port`
labels documented under [Routing](#routing) and publishes it on
`127.0.0.1:<port>`. dproxy reads those same labels, so a staged dproxy on
8080/8443 running in host-network mode discovers and routes every fleet app on
the box — letting you validate the whole fleet through `:8443` before touching
80/443, whatever is terminating TLS on 80/443 today.

Two practical notes:

- **Standing up dproxy as a nonstandard-port edge alongside the existing one.**
  Because discovery is by label and backends sit on loopback, a dproxy instance
  on 8080/8443 picks up the same fleet-labeled containers as whatever proxy
  currently owns 80/443, without disturbing it — so you can trial dproxy against
  the real backends before deciding to cut over.
- **Running dproxy itself under Compose/fleet** (rather than the `./dproxy`
  wrapper): set the *container-level* ports directly — `HTTP_PORT` / `HTTPS_PORT`
  — alongside the `ACME_*` variables, and publish the matching `-p` mappings. See
  the "Running the image directly" example under
  [Automatic certificates](#automatic-certificates-acme--lets-encrypt) for the
  full container-variable set and the `DPROXY_ACME_*` → `ACME_*` mapping.

Network modes
-------------

**Host networking (default):** dproxy shares the host network stack.
Backend containers expose ports with `-p 127.0.0.1:PORT:PORT`; nginx
reaches them at `127.0.0.1:PORT`. Works on any Linux Docker host. Set
`DPROXY_BIND_ADDR` to a specific IP when running two instances on the
same host — each instance binds to its own interface and port conflicts
are avoided.

**Bridge networking:** set `DPROXY_NETWORK=bridge`. dproxy gets `-p`
mappings and `--add-host=host.docker.internal:host-gateway`. Backend
containers must bind to `0.0.0.0` (not loopback) so that
`host.docker.internal:PORT` is reachable. Useful on Docker Desktop.
`DPROXY_BIND_ADDR` in bridge mode prefixes the Docker `-p` flags
(`-p ADDR:PORT:PORT`) rather than the nginx listen directives.

No-route page
-------------

Requests for unconfigured hostnames get a branded HTML page instead of
a TLS error. To replace it with a custom page:

```sh
-v /path/to/custom.html:/etc/dproxy/404.html:ro
```

Backend-down page
-----------------

When a proxied backend is unreachable — typically because the container
is restarting — nginx would normally emit a bare `502 Bad Gateway`.
dproxy instead serves a retro phosphor-green terminal page (sent as
`502` for `502`/`503`/`504` upstream errors) that **automatically
retries the requested URL** every few seconds and reloads as soon as the
backend answers, so a restarting service recovers without the visitor
touching anything. Each visit shows one of a rotating set of tongue-in-
cheek explanations. To replace it with a custom page:

```sh
-v /path/to/custom.html:/etc/dproxy/502.html:ro
```

Customizing proxy behavior
--------------------------

On first `./dproxy start`, dproxy extracts its built-in nginx proxy
directives to `./proxy.defaults` in your working directory and
bind-mounts that file into every container run. Edit this local copy to
change behavior across all proxied backends. Future image updates will
**not** overwrite it.

To reset to factory defaults:

```sh
rm ./proxy.defaults && ./dproxy restart
```

The file is standard nginx configuration included inside each
`location /` block. Common things to add:

**Longer timeouts** for apps with slow responses (AI inference, report
generation, large exports):

```nginx
proxy_read_timeout  300s;
proxy_send_timeout  300s;
```

**Disable buffering** for streaming responses — server-sent events
(SSE), live log tails, chunked transfer:

```nginx
proxy_buffering         off;
proxy_request_buffering off;
```

**Security headers** applied to every proxied response:

```nginx
add_header X-Frame-Options         DENY                             always;
add_header X-Content-Type-Options  nosniff                          always;
add_header Referrer-Policy         strict-origin-when-cross-origin  always;
```

**Real-IP passthrough** when dproxy sits behind a CDN or load balancer,
so upstream apps see the actual client address rather than the
intermediate proxy's IP:

```nginx
set_real_ip_from  10.0.0.0/8;
real_ip_header    X-Forwarded-For;
real_ip_recursive on;
```

The `./proxy.defaults` file ships with these options commented out.
`./dproxy nginx` dumps the full resolved nginx configuration if you want
to verify a change took effect.

dproxy commands
---------------

```
./dproxy start    - Start the container
./dproxy stop     - Stop and remove the container
./dproxy restart  - Stop then start
./dproxy status   - Show routes, cert info, config, and event log
./dproxy certs    - Issue/renew all certificates now, then reconfigure routes
./dproxy check    - Force an immediate reconfigure
./dproxy dump     - Raw route JSON from running containers
./dproxy route ls          - List static pass-through routes
./dproxy route add H EP ... - Add/replace a static route (EP is host:port)
./dproxy route rm H        - Remove a managed static route
./dproxy reload   - Send nginx a reload signal
./dproxy logs [N] - Follow container logs (optional: last N lines)
./dproxy nginx    - Run nginx -T (full config dump)
./dproxy update   - Pull latest image and restart
./dproxy help     - Full usage with all env vars
```

The status file is also readable directly:

```sh
docker exec dproxy cat /var/run/dproxy/status
```
