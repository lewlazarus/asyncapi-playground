# asyncapi-playground

A local web UI for sending schema-checked test messages to the NATS subjects of
your services, driven by the [AsyncAPI 3.0.0](https://www.asyncapi.com/docs/reference/specification/v3.0.0)
documents that [asyncapi-gen](https://github.com/lewlazarus/asyncapi-gen) generates
from your Go code.

Point it at your `asyncapi-gen.yaml` and it serves three screens.

**Playground** - pick an operation, fill in the subject parameters, headers and
payload (as JSON or with a form built from the schema), then publish or send a
request. The payload is validated against its schema before sending, and replies
are checked against the documented reply messages.

![The Playground screen: a request sent to quotes.eu.ask and its reply, checked against the documented Quote message](docs/images/playground.png)

**Explorer** - a graph of which services publish and subscribe to which subjects,
with warnings when services on the same subject disagree on the schema or name
different brokers.

![The Explorer screen: the service graph with the orders.placed subject selected, showing broker and schema warnings](docs/images/explorer.png)

**Reference** - browse each service's operations, channels, messages and schemas,
and view the document source as JSON or YAML.

![The Reference screen: the askQuote operation with its subject parameter, Go symbol, payload and reply schemas](docs/images/reference.png)

It ships as a single static binary with the UI built in. You don't need Node.js to
install or run it.

## Installation

### With Go

Requires Go 1.27 or later.

```bash
go install github.com/lewlazarus/asyncapi-playground@latest
```

### As a tool of your module

Pin the version in your `go.mod` and run it with `go tool`. This raises your
module's `go` line to 1.27 if it is lower.

```bash
go get -tool github.com/lewlazarus/asyncapi-playground@latest
```

```bash
go tool asyncapi-playground version
```

### Prebuilt binaries

Archives for Linux, macOS and Windows (amd64 and arm64) are attached to each
[GitHub release](https://github.com/lewlazarus/asyncapi-playground/releases).
Download the one for your platform, unpack it and put `asyncapi-playground` on
your `PATH`.

## Quick start

You need a project that asyncapi-gen already generates documents for, and a NATS
server to send to.

1. **Generate the documents** (skip this if they are up to date):

   ```bash
   asyncapi-gen generate
   ```

2. **Start the playground** in the directory that holds `asyncapi-gen.yaml`:

   ```bash
   asyncapi-playground --nats-url nats://localhost:4222 --open
   ```

   It prints its address (by default <http://127.0.0.1:8090>) and, with `--open`,
   opens it in your browser.

3. **Send a message.** Choose an operation on the left. The payload starts from the
   message's first example, or from a skeleton generated from the schema. Fill in
   any `{parameters}` of the subject, check that the payload shows **Valid**, and
   press **Publish** (or **Send request** for request/reply operations). The result
   shows the subject, latency and size; for a request it also shows the reply and
   whether it matches the documented reply message.

To see a request answered without starting your service, reply from the
[NATS CLI](https://github.com/nats-io/natscli) in another terminal (here for a
`users.get` subject):

```bash
nats reply users.get '{"user_id":"u_1","email":"ann@example.com","error":null}'
```

## Configuration

The playground is configured from three places:

| Source | Required | What it sets |
|---|---|---|
| `asyncapi-gen.yaml` | yes | Which services exist and where their documents are |
| `asyncapi-playground.yaml` | no | Documents to read from other paths or URLs, and fetch limits |
| Flags and environment variables | no | NATS connection, listen address, per-run overrides |

### `asyncapi-gen.yaml`: the project

The playground reads the same config file asyncapi-gen uses, so in most projects
there is nothing extra to set up. Only these keys are read; the rest belong to
asyncapi-gen and are ignored:

```yaml
version: 1                  # must be 1
output:
  dir: docs/asyncapi        # where documents are written; default docs/asyncapi
  format: yaml              # yaml or json; default yaml
services:
  - name: users             # document: docs/asyncapi/users.yaml
  - name: billing
    output: api/billing.json  # an explicit document path for this service
```

A service's document is `services[].output` if set, otherwise
`<output.dir>/<name>.<format>`. Relative paths resolve against the config file's
directory. The NATS servers to connect to come from the `servers` section of the
generated documents.

By default the file is `./asyncapi-gen.yaml`; use `-c` to read another one, either
a local path or an https URL:

```bash
asyncapi-playground -c ../shop/asyncapi-gen.yaml
```

### `asyncapi-playground.yaml`: mixing local and remote documents

Each service's document can be a local file or an http(s) URL. This lets you test
your freshly generated document against the published contracts of the services
you talk to, without checking them all out.

Put an `asyncapi-playground.yaml` next to where you start the playground (or pass
`--playground-config <path>`):

```yaml
version: 1                          # required, must be 1
project: ./asyncapi-gen.yaml        # path or URL of the project; -c wins over it

documents:                          # per-service overrides; others use asyncapi-gen.yaml
  # A plain string: a path or URL.
  users: https://raw.githubusercontent.com/acme/users-svc/v1.8.0/docs/asyncapi/users.yaml

  # A URL that needs a token.
  billing:
    url: https://git.example.com/billing/-/raw/v2.3.0/docs/asyncapi/billing.json
    token_env: GITLAB_DOCS_TOKEN    # name of the env var holding the token
    header: Authorization           # default; sent as "Bearer <token>"
    format: json                    # yaml or json, when the URL has no extension

  # A local file somewhere else.
  orders:
    path: ../orders-svc/docs/asyncapi/orders.yaml

fetch:
  timeout: 10s                      # per request; default 10s
  max_size: 10MiB                   # per document; default 10MiB
  cache: true                       # keep copies for offline use; default true
```

Notes:

- A `documents` entry is either a string or a mapping with exactly one of `url` or
  `path`. `token_env` and `header` apply to `url` only. With a header other than
  `Authorization`, the bare token is sent.
- The file never holds secrets: keys like `token` or `password` are rejected. Put the
  token in an environment variable and name it with `token_env`. Tokens are sent only
  to their URL's host and never appear in output, logs or the UI.
- Remote documents need https; plain http is allowed only for `localhost`,
  `127.0.0.1` and `::1`. A remote `asyncapi-gen.yaml` may only point to documents on
  its own host.
- Unknown keys or wrong values stop loading with an error that names the line.
- Fetched documents are cached in `<user cache dir>/asyncapi-playground` (set
  `ASYNCAPI_PLAYGROUND_CACHE_DIR` to change it). If a later fetch fails, the cached
  copy is used with a warning, so the playground still starts offline.

To override one service for a single run without editing the file, use
`--document` (repeatable):

```bash
asyncapi-playground --document users=../users-svc/docs/asyncapi/users.yaml
```

The order of precedence for a service's document is `--document`, then
`asyncapi-playground.yaml`, then `asyncapi-gen.yaml`.

### Connecting to NATS

The playground server connects to NATS on your behalf; the browser never sees
connection settings or credentials. Without any of the settings below it uses the
first NATS server listed in the documents' `servers`.

| Flag | Environment | Meaning |
|---|---|---|
| `--server <name>` | | Use this named server from the documents |
| `--nats-url <url>` | `NATS_URL` | Use this URL instead of the documents' servers |
| `--creds <file>` | `NATS_CREDS` | Credentials file |
| `--nkey <file>` | `NATS_NKEY` | NKey seed file |
| `--user`, `--password` | `NATS_USER`, `NATS_PASSWORD` | User and password |
| `--token` | `NATS_TOKEN` | Token |
| `--tlsca` | | TLS CA certificate |
| `--tlscert`, `--tlskey` | | TLS client certificate and key (give both) |

A flag wins over its environment variable, which wins over the documents' servers.

Some typical set-ups:

```bash
# A local server
asyncapi-playground --nats-url nats://localhost:4222

# A shared dev cluster with a credentials file, taken from the environment
export NATS_URL=nats://nats.dev.example.com:4222
export NATS_CREDS=$HOME/.nats/dev.creds
asyncapi-playground

# A named server from the documents, over TLS
asyncapi-playground --server staging --tlsca ca.pem --tlscert client.pem --tlskey client-key.pem
```

### Command-line reference

```text
asyncapi-playground [flags]
asyncapi-playground version
```

| Flag | Default | Meaning |
|---|---|---|
| `-c, --config <location>` | `./asyncapi-gen.yaml` | asyncapi-gen config: path or http(s) URL |
| `--playground-config <path>` | `./asyncapi-playground.yaml` if present | Playground config file |
| `--document <name>=<location>` | | Read one service's document from a path or URL (repeatable) |
| `-s, --service <name>` | all | Load only this service (repeatable) |
| `--out-dir <dir>` | from config | Override the config's `output.dir` |
| `--listen <addr>` | `127.0.0.1:8090` | Listen address |
| `--allow-remote` | off | Allow a non-loopback `--listen` address |
| `--open` | off | Open the UI in the default browser |
| `--diagnostics text\|json` | `text` | Format of start-up problems on stderr |

Plus the NATS flags listed above.

| Exit code | Meaning |
|---|---|
| 0 | Clean shutdown (Ctrl+C), or `version` |
| 2 | Nothing could be loaded |
| 3 | Usage error |
| 4 | Internal error, or the listen address is in use |

Services whose documents fail to load are reported at start-up and in the UI, and
the others keep working. Fix the files and press **Reload** in the UI; it reads all
config files and documents again.

## How sending works

- **Publish** uses Core NATS, or JetStream for operations bound to a stream (the
  result then shows the stream and sequence number). A Core publish confirms that
  the server accepted the message, not that a subscriber received it.
- **Request** waits for one reply (5 s by default, up to 60 s) and checks it against
  the operation's documented reply messages.
- The payload is sent exactly as written in the editor. To test how consumers handle
  bad input, an invalid payload can still be sent with **Send anyway if invalid**.
- Only subjects from the loaded documents can be targeted.

## Security

The playground is meant to run on your own machine. It has no login: anyone who can
reach its address can send messages with its NATS credentials. By default it
listens on `127.0.0.1` only, rejects requests for other host names, and rejects
cross-site requests from other web pages. `--allow-remote` lets it listen on other
addresses and prints a warning; use it only on a network you trust.

## Contributing

```bash
go test ./...
```

```bash
go vet ./...
```

The web UI lives in `ui/` (React, TypeScript, Vite). Its build output in `ui/dist`
is committed and embedded into the binary, because `go install` cannot run a
JavaScript build. After changing the UI, rebuild it and commit `ui/dist`:

```bash
cd ui && npm ci && npm test && npm run build
```

After changing Go or UI dependencies, regenerate the third-party license list:

```bash
scripts/third-party-notices.sh
```

CI checks both. The design and behavior are specified in
[`docs/spec`](docs/spec/00-overview.md), with decisions recorded in
[`docs/adr`](docs/adr). Every load and send problem has a code (`PG1001` …),
described in [`docs/spec/05-diagnostics.md`](docs/spec/05-diagnostics.md).

## License

Apache License 2.0; see [LICENSE](LICENSE) and [NOTICE](NOTICE). The binary
includes third-party software under its own licenses, listed in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
