# vault

HashiCorp Vault: secrets, tokens, leases, policies and transit encryption

## Capabilities

| Capability            | Safety      | Summary                                                                               |
|-----------------------|-------------|---------------------------------------------------------------------------------------|
| vault.kv.delete       | write       | Delete a secret's current version, or the versions named — undoable                   |
| vault.kv.destroy      | destructive | Destroy versions of a secret for good, for a person at a terminal                     |
| vault.kv.get          | write       | Reveal a secret's current version, or an earlier one                                  |
| vault.kv.history      | read        | A secret's versions — which is current, which are deleted or destroyed — never values |
| vault.kv.list         | read        | List secret names at a path — never values                                            |
| vault.kv.set          | write       | Set (or overwrite) a secret                                                           |
| vault.kv.tree         | read        | The whole shape of a KV mount in one call — names only                                |
| vault.kv.undelete     | write       | Bring back deleted versions of a secret                                               |
| vault.lease.show      | read        | A lease's TTL and renewability                                                        |
| vault.overview        | read        | Whether this Vault serves, and what the token can do                                  |
| vault.policy.get      | read        | One policy's own rules, as HCL                                                        |
| vault.policy.list     | read        | Every ACL policy defined on this Vault                                                |
| vault.restore         | destructive | Restore a vault.snapshot file into a Vault, for a person at a terminal                |
| vault.seal.status     | read        | Whether Vault is initialized, sealed, and what it takes to unseal it                  |
| vault.snapshot        | write       | Write a raft storage snapshot, for a person at a terminal                             |
| vault.token.status    | read        | What the current token can do, and when it expires                                    |
| vault.transit.decrypt | write       | Decrypt ciphertext back to its plaintext                                              |
| vault.transit.encrypt | write       | Encrypt caller-supplied plaintext with a Vault-managed key                            |
| vault.wrap.get        | write       | Unwrap a single-use token, once                                                       |
| vault.wrap.set        | write       | Wrap data into a single-use, TTL'd token                                              |

## Configuration

Under `plugins: vault@<digest>:` in rta's configuration, or in a profile's `set:`. An installed plugin's section is pinned to the artifact it is for, and `rta doctor` prints the exact line. The caller always wins, so a configured value is a default, never a lock. A profile can state a lock where it matters: its `only:` list fences an input to the values that connection reaches, and a call outside it is refused.

| Key             | Read By                                                                                                                                                                                                                                                                                                                                                     | Help                                                                                          |
|-----------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|-----------------------------------------------------------------------------------------------|
| ca-file         | vault.kv.delete, vault.kv.destroy, vault.kv.get, vault.kv.history, vault.kv.list, vault.kv.set, vault.kv.tree, vault.kv.undelete, vault.lease.show, vault.overview, vault.policy.get, vault.policy.list, vault.restore, vault.seal.status, vault.snapshot, vault.token.status, vault.transit.decrypt, vault.transit.encrypt, vault.wrap.get, vault.wrap.set | PEM bundle of the CA to verify the server against, in place of this machine's own trust store |
| depth           | vault.kv.tree                                                                                                                                                                                                                                                                                                                                               | how many levels to expand                                                                     |
| kv-mount        | vault.kv.delete, vault.kv.destroy, vault.kv.get, vault.kv.history, vault.kv.list, vault.kv.set, vault.kv.tree, vault.kv.undelete                                                                                                                                                                                                                            | the KV v2 secrets engine's mount path                                                         |
| namespace       | vault.kv.delete, vault.kv.destroy, vault.kv.get, vault.kv.history, vault.kv.list, vault.kv.set, vault.kv.tree, vault.kv.undelete, vault.lease.show, vault.overview, vault.policy.get, vault.policy.list, vault.restore, vault.seal.status, vault.snapshot, vault.token.status, vault.transit.decrypt, vault.transit.encrypt, vault.wrap.get, vault.wrap.set | Vault Enterprise namespace — empty for OSS or the root namespace                              |
| tls-server-name | vault.kv.delete, vault.kv.destroy, vault.kv.get, vault.kv.history, vault.kv.list, vault.kv.set, vault.kv.tree, vault.kv.undelete, vault.lease.show, vault.overview, vault.policy.get, vault.policy.list, vault.restore, vault.seal.status, vault.snapshot, vault.token.status, vault.transit.decrypt, vault.transit.encrypt, vault.wrap.get, vault.wrap.set | name to check the server's certificate for, in place of the URL's host                        |
| transit-mount   | vault.transit.decrypt, vault.transit.encrypt                                                                                                                                                                                                                                                                                                                | the transit secrets engine's mount path                                                       |
| url             | vault.kv.delete, vault.kv.destroy, vault.kv.get, vault.kv.history, vault.kv.list, vault.kv.set, vault.kv.tree, vault.kv.undelete, vault.lease.show, vault.overview, vault.policy.get, vault.policy.list, vault.restore, vault.seal.status, vault.snapshot, vault.token.status, vault.transit.decrypt, vault.transit.encrypt, vault.wrap.get, vault.wrap.set | Vault server URL                                                                              |
| wrap.set.ttl    | vault.wrap.set                                                                                                                                                                                                                                                                                                                                              | how long the token stays valid, unread — not the data's own lifetime                          |

## vault.kv.delete

A soft delete: the data of the versions named is hidden and vault.kv.undelete brings it back — nothing here is destroyed. With no `versions`, the current version. The metadata and every other version stay, so vault.kv.get still answers for those and vault.kv.history lists the deleted ones as deleted. It needs a grant naming the path, because hiding the current version is what a reader of that path sees as the secret going away.

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.kv.delete                                                                                                                                                                                              |
| summary               | Delete a secret's current version, or the versions named — undoable                                                                                                                                          |
| safety                | write                                                                                                                                                                                                        |
| idempotent            | true                                                                                                                                                                                                         |
| cli                   | rta vault kv delete \<path> \[--mount \<string>\] \[--versions \<value>...\] \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]     |
| mcp-tool              | vault_kv_delete                                                                                                                                                                                              |
| grant required (mcp)  | yes — a person must run \`rta grant allow vault.kv.delete\`, optionally naming one path                                                                                                                      |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example               | rta vault kv delete apps/billing   # delete a secret's current version                                                                                                                                       |
| example               | rta vault kv delete apps/billing --versions 2 --versions 3   # delete two versions of it                                                                                                                     |
| input:mount           | string, group target, default secret, completes, local (never offered to MCP callers), from config plugins.vault.kv-mount — the KV v2 secrets engine's mount path                                            |
| input:path            | string, required, completes — the secret's path within the mount                                                                                                                                             |
| input:versions        | stringSlice — version numbers written as text, \["2", "3"\], as vault.kv.history lists them; none means the current version                                                                                  |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.kv-mount secret                                                                                                                                                                 |
| dashboard             | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                 |

## vault.kv.destroy

The versions named are gone: the data is erased and the chain keeps only the fact that a version of that number existed. **Refuses MCP outright**, on the reasoning vault.snapshot states from the other side — vault.kv.delete hides a version and takes a grant because undelete undoes it; nothing undoes this, so no grant can name what it costs. vault.kv.history shows what you are about to lose.

| Field                 | Value                                                                                                                                                                                                 |
|-----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.kv.destroy                                                                                                                                                                                      |
| summary               | Destroy versions of a secret for good, for a person at a terminal                                                                                                                                     |
| safety                | destructive                                                                                                                                                                                           |
| idempotent            | true                                                                                                                                                                                                  |
| cli                   | rta vault kv destroy \<path> \[--mount \<string>\] --versions \<value>... \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\] |
| mcp-tool              | none — for the person at the terminal, never an agent                                                                                                                                                 |
| profiles              | --profile \<name> runs this against a configured connection; \`only:\` in a profile's entry fences an input to the values it reaches                                                                  |
| example               | rta vault kv destroy apps/billing --versions 2 --versions 3   # destroy two versions for good                                                                                                         |
| input:mount           | string, group target, default secret, completes, local (never offered to MCP callers), from config plugins.vault.kv-mount — the KV v2 secrets engine's mount path                                     |
| input:path            | string, required, completes — the secret's path within the mount                                                                                                                                      |
| input:versions        | stringSlice, required — version numbers written as text, \["2", "3"\], as vault.kv.history lists them                                                                                                 |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL        |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                    |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                  |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store            |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                           |
| set a key             | rta config set plugins.vault.kv-mount secret                                                                                                                                                          |
| dashboard             | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                          |

## vault.kv.get

Returns the secret's plaintext, which is why it needs a grant although nothing here is modified. A deleted (but not destroyed) version says so, rather than answering with an empty secret that looks the same as one that was never there.

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.kv.get                                                                                                                                                                                                 |
| summary               | Reveal a secret's current version, or an earlier one                                                                                                                                                         |
| safety                | write                                                                                                                                                                                                        |
| idempotent            | true                                                                                                                                                                                                         |
| cli                   | rta vault kv get \<path> \[--mount \<string>\] \[--version \<int>\] \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]              |
| mcp-tool              | vault_kv_get                                                                                                                                                                                                 |
| reveals               | the stored value itself, which becomes part of the caller's context; nothing is changed                                                                                                                      |
| grant required (mcp)  | yes — a person must run \`rta grant allow vault.kv.get\`, optionally naming one path                                                                                                                         |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example               | rta vault kv get app/database   # a secret's current version                                                                                                                                                 |
| example               | rta vault kv get app/database --version 2   # an earlier version of it                                                                                                                                       |
| input:mount           | string, group target, default secret, completes, local (never offered to MCP callers), from config plugins.vault.kv-mount — the KV v2 secrets engine's mount path                                            |
| input:path            | string, required, completes — the secret's path within the mount                                                                                                                                             |
| input:version         | int, default 0, a value of at least 0 — a specific version, as vault.kv.history numbers them; 0 is the current one                                                                                           |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.kv-mount secret                                                                                                                                                                 |
| dashboard             | never a tile — a tile runs on a timer with no confirmation, and this reveals a stored value                                                                                                                  |

## vault.kv.history

Every version the engine still knows about, when each was written, and whether it is the current one, deleted (hidden, and vault.kv.undelete brings it back) or destroyed (gone). The shape of the chain and never a link of it: no version's data is fetched. The count is how many earlier values vault.kv.get's `version` can still reach.

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.kv.history                                                                                                                                                                                             |
| summary               | A secret's versions — which is current, which are deleted or destroyed — never values                                                                                                                        |
| safety                | read                                                                                                                                                                                                         |
| idempotent            | true                                                                                                                                                                                                         |
| cli                   | rta vault kv history \<path> \[--mount \<string>\] \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]                               |
| mcp-tool              | vault_kv_history                                                                                                                                                                                             |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example               | rta vault kv history app/database   # the versions of one secret                                                                                                                                             |
| input:mount           | string, group target, default secret, completes, local (never offered to MCP callers), from config plugins.vault.kv-mount — the KV v2 secrets engine's mount path                                            |
| input:path            | string, required, completes — the secret's path within the mount                                                                                                                                             |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.kv-mount secret                                                                                                                                                                 |
| dashboard             | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add vault.kv.history --with path=…\` puts it there, re-run every 30s                                                            |

## vault.kv.list

Names only, never values — vault.kv.get is where a secret's data is. A name ending in "/" is itself a path, one level further to list. A KV v1 mount is listed as well as a v2 one; the capabilities that read or write a secret speak v2 only.

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.kv.list                                                                                                                                                                                                |
| summary               | List secret names at a path — never values                                                                                                                                                                   |
| safety                | read                                                                                                                                                                                                         |
| idempotent            | true                                                                                                                                                                                                         |
| cli                   | rta vault kv list \[path\] \[--mount \<string>\] \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]                                 |
| mcp-tool              | vault_kv_list                                                                                                                                                                                                |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example               | rta vault kv list app/   # the secrets under a path                                                                                                                                                          |
| input:mount           | string, group target, default secret, completes, local (never offered to MCP callers), from config plugins.vault.kv-mount — the KV v2 secrets engine's mount path                                            |
| input:path            | string, completes — list under this path; empty lists the mount's root                                                                                                                                       |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.kv-mount secret                                                                                                                                                                 |
| dashboard             | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add vault.kv.list\`, or + on it in the TUI, puts it there, re-run every 30s                                                     |

## vault.kv.set

Always creates a new version holding exactly `data`: the fields of the current version are replaced, not merged into. vault.kv.get shows what is there before this replaces it, and the version it replaces is kept — read with vault.kv.get's `version` until the mount's version limit drops it. A path whose name, or a folder on the way to it, opens with a quotation mark is refused, since a list draws another name that way.

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.kv.set                                                                                                                                                                                                 |
| summary               | Set (or overwrite) a secret                                                                                                                                                                                  |
| safety                | write                                                                                                                                                                                                        |
| idempotent            | false                                                                                                                                                                                                        |
| cli                   | rta vault kv set \<path> \[--mount \<string>\] --data \<secret>... \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]               |
| mcp-tool              | vault_kv_set                                                                                                                                                                                                 |
| grant required (mcp)  | yes — a person must run \`rta grant allow vault.kv.set\`, optionally naming one path                                                                                                                         |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:mount           | string, group target, default secret, completes, local (never offered to MCP callers), from config plugins.vault.kv-mount — the KV v2 secrets engine's mount path                                            |
| input:path            | string, required, completes — the secret's path within the mount                                                                                                                                             |
| input:data            | secretSlice, required — key=value, repeated for more than one field                                                                                                                                          |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.kv-mount secret                                                                                                                                                                 |
| dashboard             | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                 |

## vault.kv.tree

vault.kv.list answers one level at a time, and a name ending in "/" is another path to list — so learning where anything lives in somebody else's Vault means calling it over and over. This walks it once and draws the shape.

Names only, never values: vault.kv.get is where a secret's data is. A KV v1 mount is mapped as well as a v2 one; the capabilities that read or write a secret speak v2 only.

Bounded in both directions, and it says when it stopped. A folder the token may not list is marked and stepped over rather than ending the walk — a policy that grants part of a mount is the normal case, and the part you can see is still the answer you came for.

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.kv.tree                                                                                                                                                                                                |
| summary               | The whole shape of a KV mount in one call — names only                                                                                                                                                       |
| safety                | read                                                                                                                                                                                                         |
| idempotent            | true                                                                                                                                                                                                         |
| cli                   | rta vault kv tree \[path\] \[--mount \<string>\] \[--depth \<int>\] \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]              |
| mcp-tool              | vault_kv_tree                                                                                                                                                                                                |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example               | rta vault kv tree --depth 2   # the whole mount, two levels deep                                                                                                                                             |
| input:mount           | string, group target, default secret, completes, local (never offered to MCP callers), from config plugins.vault.kv-mount — the KV v2 secrets engine's mount path                                            |
| input:path            | string, completes — start here; empty walks the whole mount                                                                                                                                                  |
| input:depth           | int, default 4, a value from 1 to 20, from config plugins.vault.depth — how many levels to expand                                                                                                            |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.kv-mount secret                                                                                                                                                                 |
| dashboard             | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add vault.kv.tree\`, or + on it in the TUI, puts it there, re-run every 30s                                                     |

## vault.kv.undelete

The other half of vault.kv.delete: the versions named become readable again, exactly as they were. A destroyed version cannot come back this way or any other; vault.kv.history says which is which before you ask.

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.kv.undelete                                                                                                                                                                                            |
| summary               | Bring back deleted versions of a secret                                                                                                                                                                      |
| safety                | write                                                                                                                                                                                                        |
| idempotent            | true                                                                                                                                                                                                         |
| cli                   | rta vault kv undelete \<path> \[--mount \<string>\] --versions \<value>... \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]       |
| mcp-tool              | vault_kv_undelete                                                                                                                                                                                            |
| grant required (mcp)  | yes — a person must run \`rta grant allow vault.kv.undelete\`, optionally naming one path                                                                                                                    |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example               | rta vault kv undelete apps/billing --versions 3   # bring back one deleted version                                                                                                                           |
| input:mount           | string, group target, default secret, completes, local (never offered to MCP callers), from config plugins.vault.kv-mount — the KV v2 secrets engine's mount path                                            |
| input:path            | string, required, completes — the secret's path within the mount                                                                                                                                             |
| input:versions        | stringSlice, required — version numbers written as text, \["2", "3"\], as vault.kv.history lists them                                                                                                        |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.kv-mount secret                                                                                                                                                                 |
| dashboard             | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                 |

## vault.lease.show

When a leased secret (a database credential, an issued certificate) expires and whether it can be renewed — never the secret the lease was issued for.

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.lease.show                                                                                                                                                                                             |
| summary               | A lease's TTL and renewability                                                                                                                                                                               |
| safety                | read                                                                                                                                                                                                         |
| idempotent            | true                                                                                                                                                                                                         |
| cli                   | rta vault lease show \<id> \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]                                                       |
| mcp-tool              | vault_lease_show                                                                                                                                                                                             |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:id              | string, required — the lease ID, as the response that issued the secret reports it (lease_id)                                                                                                                |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.url http://127.0.0.1:8200                                                                                                                                                       |
| dashboard             | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add vault.lease.show --with id=…\` puts it there, re-run every 30s                                                              |

## vault.overview

Whether this Vault is worth talking to at all, in a few rows, worst first — never a secret value. `status` leads and is `ok`, or `warn` or `fail` followed by the worst fact: no active node, a raft cluster that is not healthy, a row the token may not read. Then whether this node is the active one or a standby and who leads, for raft storage whether the cluster is healthy and how many failures it tolerates, when the token expires and what it can do, how many secret engines, auth methods and policies the Vault has, and last the version and the storage.

A sealed or uninitialized Vault is its state alone: nothing else it could be asked would answer. Reading the token spends one of its uses, which a token with a use limit is told, and such a token is read for nothing else: every other row is a use more. A Vault that has not answered in ten seconds is a timeout.

The rows are seven requests: the seal status, the leader, the token, the raft state, the mounts, the auth methods and the policy list. `detail` adds the policy names, from the same request that counts them.

| Field                   | Value                                                                                                                                                                                                        |
|-------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                      | vault.overview                                                                                                                                                                                               |
| summary                 | Whether this Vault serves, and what the token can do                                                                                                                                                         |
| safety                  | read                                                                                                                                                                                                         |
| idempotent              | true                                                                                                                                                                                                         |
| cli                     | rta vault overview \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\] \[--detail\]                                                  |
| mcp-tool                | vault_overview                                                                                                                                                                                               |
| profiles                | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:url               | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace         | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token             | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file           | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name   | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key               | rta config set plugins.vault.url http://127.0.0.1:8200                                                                                                                                                       |
| action:enter (policies) | show → vault.policy.get, from a row of section policies, without a form                                                                                                                                      |
| dashboard               | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add vault.overview\`, or + on it in the TUI, puts it there, re-run every 1m                                                     |
| input:detail            | bool, default false — full detailed view                                                                                                                                                                     |

## vault.policy.get

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.policy.get                                                                                                                                                                                             |
| summary               | One policy's own rules, as HCL                                                                                                                                                                               |
| safety                | read                                                                                                                                                                                                         |
| idempotent            | true                                                                                                                                                                                                         |
| cli                   | rta vault policy get \<name> \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]                                                     |
| mcp-tool              | vault_policy_get                                                                                                                                                                                             |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:name            | string, required, completes — the policy's name, as vault.policy.list shows it                                                                                                                               |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.url http://127.0.0.1:8200                                                                                                                                                       |
| dashboard             | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add vault.policy.get --with name=…\` puts it there, re-run every 30s                                                            |

## vault.policy.list

Names, not rules — vault.policy.get shows one policy's own document. A policy names paths and capabilities, not secret values, so neither call needs a grant.

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.policy.list                                                                                                                                                                                            |
| summary               | Every ACL policy defined on this Vault                                                                                                                                                                       |
| safety                | read                                                                                                                                                                                                         |
| idempotent            | true                                                                                                                                                                                                         |
| cli                   | rta vault policy list \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]                                                            |
| mcp-tool              | vault_policy_list                                                                                                                                                                                            |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.url http://127.0.0.1:8200                                                                                                                                                       |
| action:enter          | show → vault.policy.get, from the row, without a form                                                                                                                                                        |
| dashboard             | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add vault.policy.list\`, or + on it in the TUI, puts it there, re-run every 30s                                                 |

## vault.restore

The other half of vault.snapshot — the file back into a Vault. **Refuses MCP outright** for the snapshot's reason run in reverse: the snapshot refuses because everything would leave, and a restore is everything arriving — the whole storage replaced, mounts, policies, tokens and leases included. Neither direction has a blast radius a grant could name, so both belong to the person at the keyboard.

**The restore replaces the auth state too**: tokens and leases become the snapshot's, so the token that authorized the restore may stop existing the moment it succeeds. The receipt says so, and the read-back afterwards uses seal-status — the endpoint that answers without a token.

A snapshot from a different cluster is refused by Vault itself unless `force` skips the identity check — after which the Vault can only be unsealed with the source cluster's unseal keys or KMS. The refusal names the flag and that consequence together, because the flag without the keys bricks the Vault. Needs raft (integrated) storage, like the snapshot it restores.

| Field                 | Value                                                                                                                                                                                          |
|-----------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.restore                                                                                                                                                                                  |
| summary               | Restore a vault.snapshot file into a Vault, for a person at a terminal                                                                                                                         |
| safety                | destructive                                                                                                                                                                                    |
| idempotent            | false                                                                                                                                                                                          |
| cli                   | rta vault restore \<file> \[--force\] \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]                              |
| mcp-tool              | none — for the person at the terminal, never an agent                                                                                                                                          |
| profiles              | --profile \<name> runs this against a configured connection; \`only:\` in a profile's entry fences an input to the values it reaches                                                           |
| input:file            | path, required, local (never offered to MCP callers) — the snapshot to restore — what vault.snapshot wrote                                                                                     |
| input:force           | bool — restore a snapshot from a different cluster (skips Vault's identity check; unsealing afterwards needs the source cluster's unseal keys or KMS)                                          |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                             |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                           |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store     |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                    |
| set a key             | rta config set plugins.vault.url http://127.0.0.1:8200                                                                                                                                         |
| dashboard             | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                   |

## vault.seal.status

Where the vault is and what it would take to open it, without opening it or touching a single secret. Answerable before authentication even matters — a sealed Vault refuses every token, including a valid one, so this is the first thing worth checking when anything else here fails.

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.seal.status                                                                                                                                                                                            |
| summary               | Whether Vault is initialized, sealed, and what it takes to unseal it                                                                                                                                         |
| safety                | read                                                                                                                                                                                                         |
| idempotent            | true                                                                                                                                                                                                         |
| cli                   | rta vault seal status \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]                                                            |
| mcp-tool              | vault_seal_status                                                                                                                                                                                            |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.url http://127.0.0.1:8200                                                                                                                                                       |
| dashboard             | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add vault.seal.status\`, or + on it in the TUI, puts it there, re-run every 30s                                                 |

## vault.snapshot

Vault's own backup: the whole storage, as Vault stores it. **Refuses MCP outright** rather than asking for a grant, the line keys.backup and kv.copy draw — a snapshot of everything has no blast radius a grant could name, and an agent that needs a secret asks for vault.kv.get with a grant naming that path.

A snapshot rather than a KV export, and the difference is whether it restores. A Vault is not its secrets: it is mounts, auth methods, policies, entities, leases and transit keys that nothing can re-derive. Walking the KV tree and writing what comes back produces a file that looks like a backup and restores none of that.

It is also the safer artifact. What lands on disk is still sealed — restoring needs the same unseal keys or the same KMS — where an export would be every secret in the clear. Needs raft (integrated) storage and a token allowed to read sys/storage/raft/snapshot; with any other storage backend Vault has no such endpoint and this says so. Written with O_EXCL at mode 0600, never over an existing file, and a run that fails takes its partial file with it.

| Field                 | Value                                                                                                                                                                                          |
|-----------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.snapshot                                                                                                                                                                                 |
| summary               | Write a raft storage snapshot, for a person at a terminal                                                                                                                                      |
| safety                | write                                                                                                                                                                                          |
| idempotent            | false                                                                                                                                                                                          |
| cli                   | rta vault snapshot \[--out \<path>\] \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]                               |
| mcp-tool              | none — for the person at the terminal, never an agent                                                                                                                                          |
| profiles              | --profile \<name> runs this against a configured connection; \`only:\` in a profile's entry fences an input to the values it reaches                                                           |
| input:out             | path, local (never offered to MCP callers) — file to write the snapshot to; refused if it already exists                                                                                       |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                             |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                           |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store     |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                    |
| set a key             | rta config set plugins.vault.url http://127.0.0.1:8200                                                                                                                                         |
| dashboard             | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                   |

## vault.token.status

Always the caller's own token (Vault's own `auth/token/lookup-self`) — looking up an arbitrary other token by value would need that value as an input, which is a second credential to handle for a question this plugin does not otherwise need to answer. Metadata only: policies, TTL, renewability — never a value this token could itself go on to reveal.

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.token.status                                                                                                                                                                                           |
| summary               | What the current token can do, and when it expires                                                                                                                                                           |
| safety                | read                                                                                                                                                                                                         |
| idempotent            | true                                                                                                                                                                                                         |
| cli                   | rta vault token status \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]                                                           |
| mcp-tool              | vault_token_status                                                                                                                                                                                           |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.url http://127.0.0.1:8200                                                                                                                                                       |
| dashboard             | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add vault.token.status\`, or + on it in the TUI, puts it there, re-run every 30s                                                |

## vault.transit.decrypt

The reveal half of transit: whoever holds the ciphertext gets the plaintext back, so it needs a grant, as vault.kv.get does.

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.transit.decrypt                                                                                                                                                                                        |
| summary               | Decrypt ciphertext back to its plaintext                                                                                                                                                                     |
| safety                | write                                                                                                                                                                                                        |
| idempotent            | true                                                                                                                                                                                                         |
| cli                   | rta vault transit decrypt \<key> \[--mount \<string>\] --ciphertext \<text> \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]      |
| mcp-tool              | vault_transit_decrypt                                                                                                                                                                                        |
| reveals               | the stored value itself, which becomes part of the caller's context; nothing is changed                                                                                                                      |
| grant required (mcp)  | yes — a person must run \`rta grant allow vault.transit.decrypt\`, optionally naming one key                                                                                                                 |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example               | rta vault transit decrypt app --ciphertext vault:v1:8SDd3WHDOjf7mq69CyCqYjBXAiQQAVZRkFM13ok481zoCmHnSeDX9vyf7w==   # decrypt a ciphertext                                                                    |
| input:mount           | string, group target, default transit, completes, local (never offered to MCP callers), from config plugins.vault.transit-mount — the transit secrets engine's mount path                                    |
| input:key             | string, required, completes — the transit key's name                                                                                                                                                         |
| input:ciphertext      | text, required — the vault:v#:... ciphertext to decrypt                                                                                                                                                      |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.transit-mount transit                                                                                                                                                           |
| dashboard             | never a tile — a tile runs on a timer with no confirmation, and this reveals a stored value                                                                                                                  |

## vault.transit.encrypt

Nothing is revealed that the caller did not already hand over — the plaintext is theirs, only the ciphertext comes back — but the key is used to produce it, which is why this needs a grant. The key itself never leaves Vault. The ciphertext is the `vault:v1:...` text vault.transit.decrypt takes back.

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.transit.encrypt                                                                                                                                                                                        |
| summary               | Encrypt caller-supplied plaintext with a Vault-managed key                                                                                                                                                   |
| safety                | write                                                                                                                                                                                                        |
| idempotent            | false                                                                                                                                                                                                        |
| cli                   | rta vault transit encrypt \<key> \[--mount \<string>\] --plaintext \<secret> \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]     |
| mcp-tool              | vault_transit_encrypt                                                                                                                                                                                        |
| grant required (mcp)  | yes — a person must run \`rta grant allow vault.transit.encrypt\`                                                                                                                                            |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:mount           | string, group target, default transit, completes, local (never offered to MCP callers), from config plugins.vault.transit-mount — the transit secrets engine's mount path                                    |
| input:key             | string, required, completes — the transit key's name                                                                                                                                                         |
| input:plaintext       | secret, required — the value to encrypt                                                                                                                                                                      |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.transit-mount transit                                                                                                                                                           |
| dashboard             | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                 |

## vault.wrap.get

Consumes the token: a second call against the same token gets Vault's own "wrapping token is not valid or does not exist" refusal, from Vault itself rather than anything this plugin tracks. A dry run does not spend the one read this token has: it asks Vault for the creation time, path and TTL instead, without the payload.

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.wrap.get                                                                                                                                                                                               |
| summary               | Unwrap a single-use token, once                                                                                                                                                                              |
| safety                | write                                                                                                                                                                                                        |
| idempotent            | false                                                                                                                                                                                                        |
| cli                   | rta vault wrap get \<wrapping-token> \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]                                             |
| mcp-tool              | vault_wrap_get                                                                                                                                                                                               |
| grant required (mcp)  | yes — a person must run \`rta grant allow vault.wrap.get\`                                                                                                                                                   |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:wrapping-token  | secret, required — the token vault.wrap.set returned — not the Vault token this plugin logs in with                                                                                                          |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.url http://127.0.0.1:8200                                                                                                                                                       |
| dashboard             | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                 |

## vault.wrap.set

The recipient calls vault.wrap.get with the token this returns, once — Vault destroys the cubbyhole the instant it is read, by anyone, so a second read (an eavesdropper, a retry) gets nothing. `ttl` is a duration such as 5m, and it bounds how long the token waits unread.

| Field                 | Value                                                                                                                                                                                                        |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                    | vault.wrap.set                                                                                                                                                                                               |
| summary               | Wrap data into a single-use, TTL'd token                                                                                                                                                                     |
| safety                | write                                                                                                                                                                                                        |
| idempotent            | false                                                                                                                                                                                                        |
| cli                   | rta vault wrap set --data \<secret>... \[--ttl \<string>\] \[--url \<string>\] \[--namespace \<string>\] \[--token \<secret>\] \[--ca-file \<string>\] \[--tls-server-name \<string>\]                       |
| mcp-tool              | vault_wrap_set                                                                                                                                                                                               |
| grant required (mcp)  | yes — a person must run \`rta grant allow vault.wrap.set\`                                                                                                                                                   |
| profiles              | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow vault --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:data            | secretSlice, required — key=value, repeated for more than one field                                                                                                                                          |
| input:ttl             | string, default 5m, completes, from config plugins.vault.wrap.set.ttl — how long the token stays valid, unread — not the data's own lifetime                                                                 |
| input:url             | string, group network, default http://127.0.0.1:8200, local (never offered to MCP callers), from config plugins.vault.url, filled by a profile's tunnel (the forward's url) — Vault server URL               |
| input:namespace       | string, group target, local (never offered to MCP callers), from config plugins.vault.namespace — Vault Enterprise namespace — empty for OSS or the root namespace                                           |
| input:token           | secret, group credentials, local (never offered to MCP callers), from $RTA_VAULT_TOKEN — Vault token                                                                                                         |
| input:ca-file         | string, group tls, local (never offered to MCP callers), from config plugins.vault.ca-file — PEM bundle of the CA to verify the server against, in place of this machine's own trust store                   |
| input:tls-server-name | string, group tls, local (never offered to MCP callers), from config plugins.vault.tls-server-name — name to check the server's certificate for, in place of the URL's host                                  |
| set a key             | rta config set plugins.vault.wrap.set.ttl 5m                                                                                                                                                                 |
| dashboard             | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                 |
