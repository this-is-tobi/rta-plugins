# RTA plugins :electric_plug:

The first-party plugins for [rta](https://github.com/this-is-tobi/rta), and the index rta installs them from. Each is a separate binary you install only if you want it — none is linked into `rta`, so the ones you skip cost you nothing.

| Plugin | Service | Capabilities |
| --- | --- | --- |
| [`pg`](./plugins/pg/) | PostgreSQL | 13 |
| [`mysql`](./plugins/mysql/) | MySQL. Reaches a MariaDB server for the capabilities that connect in-process, but not for `dump`/`restore`, which pass MySQL 8's own flags to a client that has them | 12 |
| [`mariadb`](./plugins/mariadb/) | MariaDB, adding Galera cluster state to the replication view, and a `dump`/`restore` pair spelled the way that client spells it | 12 |
| [`etcd`](./plugins/etcd/) | etcd v3: cluster health, members, leases, the keyspace, and a snapshot of the whole backend | 7 |
| [`qdrant`](./plugins/qdrant/) | Qdrant: collections, their configuration and index health | 7 |
| [`redis`](./plugins/redis/) | Redis: health, memory, persistence, replication, the keyspace and the slow log — over RESP spoken in-package, no client library | 10 |
| [`s3`](./plugins/s3/) | S3-compatible object storage | 14 |
| [`terraform`](./plugins/terraform/) | Terraform and OpenTofu: outputs, state, workspaces and drift, read from a working directory through the binary you already run — never an apply | 6 |
| [`vault`](./plugins/vault/) | HashiCorp Vault | 20 |
| [`openstack`](./plugins/openstack/) | OpenStack: servers, networks, security groups, floating addresses, volumes and quota usage of one project, with servers powered and volumes snapshotted behind a grant — stdlib HTTP against the catalog Keystone returns, with an application credential | 11 |
| [`kube`](./plugins/kube/) | Kubernetes, through the `kubectl` you already have | 28 |
| [`cnpg`](./plugins/cnpg/) | CloudNativePG: clusters at a glance, their health, replication, backups and volumes, and asking for a backup now | 7 |
| [`argocd`](./plugins/argocd/) | Argo CD: applications with their sync, health and why, their resources, clusters and repositories, and a diff, a refresh and a sync behind a grant naming the application — stdlib HTTP against the REST API, acting as the token it is given | 9 |
| [`docker`](./plugins/docker/) | Containers, their logs, images and volumes over the local daemon socket | 11 |
| [`gitlab`](./plugins/gitlab/) | GitLab: projects, issues, merge requests with their approvals and pipelines, CI pipelines and their jobs, retried or cancelled behind a grant, job logs behind a grant, and releases — stdlib HTTP against the REST API, acting as the token it is given | 14 |
| [`keycloak`](./plugins/keycloak/) | Keycloak: users, clients, roles, flows, sessions and events, and a realm graded against named controls — stdlib HTTP against the Admin REST API, acting as a service account, never an administrator | 12 |
| [`github`](./plugins/github/) | GitHub: repositories, issues, pull requests with their reviews and checks, Actions runs and their jobs, retried or cancelled behind a grant, job logs behind a grant, and releases — stdlib HTTP against the REST API, acting as the token it is given | 13 |
| [`archive`](./plugins/archive/) | Archives looked into, unpacked and made safely: zip, tar, gzip, zstd, snappy and bzip2, sealed with age — every entry judged before a byte is written, and written through the folder opened as a root | 4 |
| [`convert`](./plugins/convert/) | Documents converted with pandoc: Word, OpenDocument, EPUB, PowerPoint, Excel, HTML and more read as Markdown behind a grant, or written to a new file — pandoc fed one document on standard input, in its sandbox, bounded in size, memory and time | 3 |
| [`pdf`](./plugins/pdf/) | PDF files read and rearranged: a page shown as it looks, text page by page behind a grant, what a PDF is, pages extracted, merged and rotated into a new file — PDFium compiled to WebAssembly, with no file system, capped memory and a time limit | 6 |

Every one draws the same line in the same place: the read tier describes the thing, and anything that returns a value somebody stored is a write. `mysql.schema` tells you a database's shape and `mysql.query` returns its rows. That is what makes read worth granting.

## Installing

rta knows this index by name:

```bash
rta plugin index add official
rta plugin search postgres
rta plugin install pg
```

Install is where claims meet evidence: rta fetches the release archive, hashes it, launches it in the same sandbox any load uses, and refuses if what it declares is not what the index said. Installing is the trust decision. [Using plugins](https://github.com/this-is-tobi/rta/blob/main/docs/40-plugins/10-plugins.md) is the whole model — trust, credential grants, confinement, upgrades.

The plugins here need rta 0.98.0 or later. An older rta says so when it is asked to install or upgrade one, and keeps the build it has.

## The layout

Each folder its purpose. `plugins/<name>/` is a plugin's module. `index/<name>.yaml` is the manifest the release pipeline generated from that plugin's released binaries, and `index/` is what rta reads when this repository is attached — never edited by hand.

## Building from source

```bash
make install              # every plugin, beside your rta
make install PLUGIN=pg    # just that one
make trust                # install, then approve the ones built here — and only those
```

A binary on your `$PATH` is not consent: rta loads a plugin by running it, so a build you made still needs `rta plugin trust <name>` (or `make trust`), and a rebuild needs it again, because trust binds to the artifact's digest.

`make index` writes an attachable index from the binaries just built — `rta plugin index add local $PWD/dist/index` — so the full install path can be rehearsed on this machine.

## How a release works

Every plugin is versioned on its own. A release is tagged `plugins/<name>/v<x.y.z>` — `plugins/pg/v0.3.0` — which is also what `go install github.com/this-is-tobi/rta-plugins/plugins/pg@v0.3.0` resolves. release-please opens one pull request for every plugin a merged commit touched; merging it cuts one release per plugin, four archives each (`darwin`, `linux` × `amd64`, `arm64`), with SLSA provenance, an SBOM and a cosign signature on the checksums file. The pipeline then regenerates `index/<name>.yaml` from the binaries it just built and commits it — a manifest is never written by hand.

Verify a downloaded archive: the checksum proves it is intact, and the attestation that it was built by this repository's release workflow from the tagged commit. The attestation's subjects are the archives, so it is an archive that is verified, never `checksums.txt` itself:

```bash
os=$(uname -s | tr A-Z a-z); arch=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
shasum -a 256 -c checksums.txt --ignore-missing     # sha256sum on Linux
gh attestation verify rta-plugin-pg_*_"${os}"_"${arch}".tar.gz \
  --repo this-is-tobi/rta-plugins --source-ref refs/heads/main \
  --signer-workflow this-is-tobi/github-workflows/.github/workflows/attest-go.yml
```

`checksums.txt` carries a keyless cosign signature of its own, `checksums.txt.cosign.bundle`, verified as rta's own release is, with `this-is-tobi/rta-plugins` as the repository that called the workflow: [Verify a download](https://github.com/this-is-tobi/rta/blob/main/docs/95-reference/30-verify-a-download.md). `rta plugin install` checks every archive against the sha256 its index states before anything runs.

## Writing your own

rta's [Writing a plugin](https://github.com/this-is-tobi/rta/blob/main/docs/40-plugins/20-writing-a-plugin.md) is the guide; `rta plugin new` scaffolds one that builds and runs. These eighteen are worked examples, each adding one idea, in the order worth reading them (`eol`, the smallest, is built into rta itself and is the one to read first):

| Read | For |
| --- | --- |
| [`kube`](./plugins/kube/) | Shelling out to a tool the operator already has instead of linking its client library, and why |
| [`cnpg`](./plugins/cnpg/) | One plain API read against a Custom Resource, declaring a credential need rather than assuming one, and a single write among reads |
| [`mysql`](./plugins/mysql/) | A connection: declared inputs, a secret a profile fills, an endpoint role a tunnel can fill |
| [`mariadb`](./plugins/mariadb/) | Two plugins over one service family without either becoming a fork of the other |
| [`pg`](./plugins/pg/) | Safety classes doing real work — three dumps graded by what a grant can name, two refusing MCP outright |
| [`s3`](./plugins/s3/) | Live completion from the service, and a download that refuses any key landing outside the directory you named |
| [`terraform`](./plugins/terraform/) | A reveal built for piping: one output's raw value behind a grant naming it, and a plan gated for what it runs rather than what it changes |
| [`vault`](./plugins/vault/) | A plugin where almost everything is a secret, and what that does to every declaration |
| [`openstack`](./plugins/openstack/) | A service catalog as the source of every address, and credentials taken as settings rather than read out of a file holding every cloud's |
| [`etcd`](./plugins/etcd/) · [`qdrant`](./plugins/qdrant/) | Tree views, and a plugin whose whole subject is a keyspace |
| [`redis`](./plugins/redis/) | Speaking a wire protocol in-package when the client library would triple the binary |
| [`keycloak`](./plugins/keycloak/) | A plugin whose whole reason to exist is an audit: `pkg/findings` from a plugin, a representation decoded into a shape that has no field for the secret it carries, and a credential exchanged for a five-minute token on every call |
| [`github`](./plugins/github/) | A hosted API with an hourly budget: every capability kept off the automatic dashboard, a redirect followed only where the token already goes |
| [`docker`](./plugins/docker/) | A local daemon socket rather than a network endpoint |
| [`argocd`](./plugins/argocd/) | An API that hands every reader the passwords in an application's parameters: what is never asked for, what is taken out of the server's own messages, and a sync that can only do what git says |
| [`gitlab`](./plugins/gitlab/) | A self-managed instance as the default case: nested group paths as one encoded segment, and a redirect followed only where the token already goes |
| [`archive`](./plugins/archive/) | A plugin that writes where an agent asks: paths rta judges against the MCP roots, a destination opened as an `os.Root`, and bounds only the operator can raise |
| [`convert`](./plugins/convert/) | Shelling out to a tool that parses untrusted input: every argument the plugin's own, the document on standard input, an empty environment, and bounds the tool cannot outgrow |
| [`pdf`](./plugins/pdf/) | A native parser of untrusted input run in a WebAssembly sandbox instead: no file system, a memory cap, a stop that reaches inside the parser, an instance per call |

Third-party plugins are not yet accepted into this index. Publish your own — an index is a git repository with one directory in it, and `rta plugin index add <name> <repository>` attaches it like any other.

## Development

`make ci` runs what CI runs. Every module pins a released rta; `make dev RTA_DIR=../rta` points a workspace at a checkout for an SDK edit loop, and `make dev-off` removes it. A `replace` never lands in a go.mod.

With [mise](https://mise.jdx.dev) installed, `mise trust && mise install` in the checkout fetches the Go the modules name and the rta release `.rta-version` pins — the one CI renders each README and the index with, so `make docs-drift` here compares against the same rta it does there.

Security reports: [SECURITY.md](./SECURITY.md).
