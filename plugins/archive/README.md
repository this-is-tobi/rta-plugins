# archive

Archives looked into, unpacked and made safely: zip, tar, gzip, zstd, snappy, bzip2, sealed with age

## Capabilities

| Capability     | Safety | Summary                                                                           |
|----------------|--------|-----------------------------------------------------------------------------------|
| archive.list   | read   | What an archive holds, and what unpacking it would refuse or change               |
| archive.pack   | write  | Pack a file or a folder into an archive, leaving out files named like credentials |
| archive.unpack | write  | Unpack an archive into a folder, refusing anything that would land outside it     |

## Configuration

Under `plugins: archive@<digest>:` in rta's configuration, or in a profile's `set:`. An installed plugin's section is pinned to the artifact it is for, and `rta doctor` prints the exact line. The caller always wins, so a configured value is a default, never a lock. A profile can state a lock where it matters: its `only:` list fences an input to the values that connection reaches, and a call outside it is refused.

| Key              | Read By                      | Help                                                                                  |
|------------------|------------------------------|---------------------------------------------------------------------------------------|
| identity         | archive.list, archive.unpack | an age identity file, to open an archive sealed to its key                            |
| list.limit       | archive.list                 | how many entries to show                                                              |
| max-entries      | archive.list, archive.unpack | the most entries an archive may hold                                                  |
| max-mib          | archive.list, archive.unpack | the most an archive may unpack to, in MiB                                             |
| max-ratio        | archive.list, archive.unpack | the most an archive may unpack to, as a multiple of its own size                      |
| recipients       | archive.pack                 | a key to seal a .age archive to — age1pq1… (post-quantum), age1… or ssh-…; repeatable |
| with-credentials | archive.pack                 | include files named like credentials, which are otherwise left out                    |

## archive.list

Every entry — name, kind, size, when it was changed, and for a zip what it is compressed to — with what `archive.unpack` would refuse about it: a path that climbs out of the folder or is absolute, a link that leads out or that a later entry is written through, a device file, a zip entry that is encrypted or compressed in a way this does not read, a second entry for the same path. Below the table, the verdict, and what the archive unpacks to against the operator's bounds: on the whole of it, whatever `folder` and `problems` leave out of the table.

Nothing is written. A tar is decompressed to be listed, counted against the same bounds as an unpacking, so a bomb is stopped here too.

| Field             | Value                                                                                                                                                                                                          |
|-------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                | archive.list                                                                                                                                                                                                   |
| summary           | What an archive holds, and what unpacking it would refuse or change                                                                                                                                            |
| safety            | read                                                                                                                                                                                                           |
| idempotent        | true                                                                                                                                                                                                           |
| cli               | rta archive list \<file> \[--folder \<string>\] \[--problems\] \[--limit \<int>\] \[--max-mib \<int>\] \[--max-entries \<int>\] \[--max-ratio \<int>\] \[--identity \<path>\] \[--passphrase \<secret>\]       |
| mcp-tool          | archive_list                                                                                                                                                                                                   |
| profiles          | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow archive --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example           | rta archive list '~/Downloads/release.tar.gz'   # look inside before unpacking                                                                                                                                 |
| example           | rta archive list '~/Downloads/bundle.zip' --problems   # only what is wrong with it                                                                                                                            |
| example           | rta archive list '~/Downloads/release.tar.gz' --folder docs   # one folder of a large one                                                                                                                      |
| input:file        | path, required — the archive                                                                                                                                                                                   |
| input:folder      | string, default ., completes — only what is in this folder of the archive, at any depth                                                                                                                        |
| input:problems    | bool, default false — only the entries unpacking would refuse or change                                                                                                                                        |
| input:limit       | int, default 500, a value from 1 to 100000, from config plugins.archive.list.limit — how many entries to show                                                                                                  |
| input:max-mib     | int, group target, default 2048, a value from 1 to 1048576, local (never offered to MCP callers), from config plugins.archive.max-mib — the most an archive may unpack to, in MiB                              |
| input:max-entries | int, group target, default 100000, a value from 1 to 10000000, local (never offered to MCP callers), from config plugins.archive.max-entries — the most entries an archive may hold                            |
| input:max-ratio   | int, group target, default 1000, a value from 2 to 1000000, local (never offered to MCP callers), from config plugins.archive.max-ratio — the most an archive may unpack to, as a multiple of its own size     |
| input:identity    | path, local (never offered to MCP callers), from config plugins.archive.identity — an age identity file, to open an archive sealed to its key                                                                  |
| input:passphrase  | secret, group credentials, local (never offered to MCP callers), from $RTA_ARCHIVE_PASSPHRASE — the passphrase an archive is sealed with, or opened with                                                       |
| set a key         | rta config set plugins.archive.list.limit 500                                                                                                                                                                  |
| action:u          | unpack → archive.unpack, from this record                                                                                                                                                                      |
| dashboard         | not on the automatic dashboard — it needs to be told what to look at; \`rta dashboard add archive.list --with file=…\` puts it there, re-run every 30s                                                         |

## archive.pack

Packs `from` into `out`, whose name says the format: .zip, .tar, .tar.gz, .tar.zst or .tar.sz for a folder or a file, .gz, .zst or .sz for one file. A name ending in .age seals it with age — to `recipient` keys (post-quantum age1pq1…, or age1… and SSH keys, which the receipt names as not post-quantum), or else to the operator's passphrase. Nothing already there is overwritten, and the archive is written readable by its owner only.

Files named like credentials — .env and its variants, private keys and certificates (.pem, .key, .p12, .pfx), id_rsa and its kind, .netrc, .npmrc, .pypirc, .git-credentials, .pgpass, Terraform state, and any folder called secrets, .ssh, .aws or .gnupg — are left out and named in the receipt; only the operator can include them. Links are stored as links, never followed, so packing a folder never reaches out of it; devices, pipes and sockets are skipped. No owner or user name is recorded.

| Field                  | Value                                                                                                                                                                                                          |
|------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                     | archive.pack                                                                                                                                                                                                   |
| summary                | Pack a file or a folder into an archive, leaving out files named like credentials                                                                                                                              |
| safety                 | write                                                                                                                                                                                                          |
| idempotent             | true                                                                                                                                                                                                           |
| cli                    | rta archive pack \<from> --out \<path> \[--recipient \<value>...\] \[--passphrase \<secret>\] \[--with-credentials\]                                                                                           |
| mcp-tool               | archive_pack                                                                                                                                                                                                   |
| grant required (mcp)   | yes — a person must run \`rta grant allow archive.pack\`, optionally naming one out                                                                                                                            |
| profiles               | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow archive --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example                | rta archive pack '~/work/report' --out '~/work/report.tar.zst'   # pack a folder                                                                                                                               |
| example                | rta archive pack '~/work/report' --out '~/work/report.tar.zst.age' --recipient age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p   # seal it to a key                                             |
| input:from             | path, required — the file or folder to pack                                                                                                                                                                    |
| input:out              | path, required — the archive to write, named for its format; never overwritten                                                                                                                                 |
| input:recipient        | stringSlice, from config plugins.archive.recipients — a key to seal a .age archive to — age1pq1… (post-quantum), age1… or ssh-…; repeatable                                                                    |
| input:passphrase       | secret, group credentials, local (never offered to MCP callers), from $RTA_ARCHIVE_PASSPHRASE — the passphrase an archive is sealed with, or opened with                                                       |
| input:with-credentials | bool, group target, default false, local (never offered to MCP callers), from config plugins.archive.with-credentials — include files named like credentials, which are otherwise left out                     |
| set a key              | rta config set plugins.archive.recipients \<value>                                                                                                                                                             |
| dashboard              | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                   |

## archive.unpack

Unpacks into `into`, made when missing, and refuses the whole archive — before writing anything — when one entry would climb out of it, is an absolute path, is a link that leads out or a file written through a link the archive made, is a device, pipe or socket, is encrypted by the zip itself or compressed in a way this does not read, or would overwrite something already there. What it unpacks to is counted as it is decompressed, against bounds the operator sets: a total, a number of entries, and a multiple of the archive's own size past the first 16 MiB. Setuid, setgid and world-write bits are dropped and no owner is set.

Every write goes through the folder opened as a root, so nothing in the archive can reach outside it even through a path the checks did not foresee. A dry run reads and judges the whole archive and writes nothing. `archive.list` shows every entry and what is wrong with it.

| Field                | Value                                                                                                                                                                                                          |
|----------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | archive.unpack                                                                                                                                                                                                 |
| summary              | Unpack an archive into a folder, refusing anything that would land outside it                                                                                                                                  |
| safety               | write                                                                                                                                                                                                          |
| idempotent           | true                                                                                                                                                                                                           |
| cli                  | rta archive unpack \<file> --into \<path> \[--max-mib \<int>\] \[--max-entries \<int>\] \[--max-ratio \<int>\] \[--identity \<path>\] \[--passphrase \<secret>\]                                               |
| mcp-tool             | archive_unpack                                                                                                                                                                                                 |
| grant required (mcp) | yes — a person must run \`rta grant allow archive.unpack\`, optionally naming one into                                                                                                                         |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow archive --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example              | rta archive unpack '~/Downloads/release.tar.gz' --into '~/work/release'   # unpack a download                                                                                                                  |
| input:file           | path, required — the archive                                                                                                                                                                                   |
| input:into           | path, required — the folder to unpack into; made when missing                                                                                                                                                  |
| input:max-mib        | int, group target, default 2048, a value from 1 to 1048576, local (never offered to MCP callers), from config plugins.archive.max-mib — the most an archive may unpack to, in MiB                              |
| input:max-entries    | int, group target, default 100000, a value from 1 to 10000000, local (never offered to MCP callers), from config plugins.archive.max-entries — the most entries an archive may hold                            |
| input:max-ratio      | int, group target, default 1000, a value from 2 to 1000000, local (never offered to MCP callers), from config plugins.archive.max-ratio — the most an archive may unpack to, as a multiple of its own size     |
| input:identity       | path, local (never offered to MCP callers), from config plugins.archive.identity — an age identity file, to open an archive sealed to its key                                                                  |
| input:passphrase     | secret, group credentials, local (never offered to MCP callers), from $RTA_ARCHIVE_PASSPHRASE — the passphrase an archive is sealed with, or opened with                                                       |
| set a key            | rta config set plugins.archive.max-mib 2048                                                                                                                                                                    |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                   |
