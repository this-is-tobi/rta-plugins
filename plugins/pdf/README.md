# pdf

PDF files read and rearranged by PDFium in a WebAssembly sandbox: show a page, text, merge, rotate

## Capabilities

| Capability  | Safety | Summary                                                                                          |
|-------------|--------|--------------------------------------------------------------------------------------------------|
| pdf.extract | write  | Copy some pages of a PDF, in the order named, into a new PDF                                     |
| pdf.inspect | read   | What a PDF is: pages, version, whether it holds text or scans, encryption, metadata, attachments |
| pdf.merge   | write  | Join two PDFs, one after the other, into a new PDF                                               |
| pdf.rotate  | write  | Turn pages of a PDF a quarter, half or three quarters clockwise, into a new PDF                  |
| pdf.show    | read   | Show a page of a PDF as it looks, drawn by PDFium in a WebAssembly sandbox                       |
| pdf.text    | write  | The text of a PDF, page by page, read by PDFium in a WebAssembly sandbox                         |

## Configuration

Under `plugins: pdf@<digest>:` in rta's configuration, or in a profile's `set:`. An installed plugin's section is pinned to the artifact it is for, and `rta doctor` prints the exact line. The caller always wins, so a configured value is a default, never a lock. A profile can state a lock where it matters: its `only:` list fences an input to the values that connection reaches, and a call outside it is refused.

| Key          | Read By                                                             | Help                                                         |
|--------------|---------------------------------------------------------------------|--------------------------------------------------------------|
| heap-mib     | pdf.extract, pdf.inspect, pdf.merge, pdf.rotate, pdf.show, pdf.text | the most memory PDFium may use, in MiB                       |
| max-mib      | pdf.extract, pdf.inspect, pdf.merge, pdf.rotate, pdf.show, pdf.text | the largest PDF read, and the largest written, in MiB        |
| text.max-kib | pdf.text                                                            | the longest answer, in KiB; a longer one is refused, not cut |
| timeout      | pdf.extract, pdf.inspect, pdf.merge, pdf.rotate, pdf.show, pdf.text | how long one call may take                                   |

## pdf.extract

Writes the pages `pages` names ("3", "1-4,9", "4,1,2" — in that order, a page named twice is copied twice) of `file` into the new PDF `out`. Splitting a PDF is one call per part. Nothing already there is overwritten, the file is written readable by its owner only, and an encrypted PDF is refused, since its pages would be written without that protection.

| Field                | Value                                                                                                                                                                                                      |
|----------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | pdf.extract                                                                                                                                                                                                |
| summary              | Copy some pages of a PDF, in the order named, into a new PDF                                                                                                                                               |
| safety               | write                                                                                                                                                                                                      |
| idempotent           | true                                                                                                                                                                                                       |
| cli                  | rta pdf extract \<file> --pages \<string> --out \<path> \[--max-mib \<int>\] \[--heap-mib \<int>\] \[--timeout \<duration>\]                                                                               |
| mcp-tool             | pdf_extract                                                                                                                                                                                                |
| grant required (mcp) | yes — a person must run \`rta grant allow pdf.extract\`, optionally naming one out                                                                                                                         |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow pdf --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example              | rta pdf extract '~/Documents/deck.pdf' --pages 1-3,12 --out '~/Documents/summary.pdf'   # the first three pages and the last one                                                                           |
| input:file           | path, required — the PDF to copy pages from                                                                                                                                                                |
| input:pages          | string, required — the pages to copy, in order, as "3" or "1-4,9"                                                                                                                                          |
| input:out            | path, required — the PDF to write; never overwritten                                                                                                                                                       |
| input:max-mib        | int, group target, default 64, a value from 1 to 1024, local (never offered to MCP callers), from config plugins.pdf.max-mib — the largest PDF read, and the largest written, in MiB                       |
| input:heap-mib       | int, group target, default 1024, a value from 64 to 4096, local (never offered to MCP callers), from config plugins.pdf.heap-mib — the most memory PDFium may use, in MiB                                  |
| input:timeout        | duration, group target, default 2m, a value from 1s to 1h, local (never offered to MCP callers), from config plugins.pdf.timeout — how long one call may take                                              |
| set a key            | rta config set plugins.pdf.max-mib 64                                                                                                                                                                      |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                               |

## pdf.inspect

Reads `file` and says what it is: how many pages, the PDF version, whether its first pages hold text or only images (a scan, which needs character recognition this plugin does not do), whether it is encrypted, the title, author and dates its metadata states, and how many attached files and JavaScript actions it carries — counted, never opened or run.

Not the text: `pdf.text` reads that, behind a grant.

| Field          | Value                                                                                                                                                                                                                                                                                      |
|----------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id             | pdf.inspect                                                                                                                                                                                                                                                                                |
| summary        | What a PDF is: pages, version, whether it holds text or scans, encryption, metadata, attachments                                                                                                                                                                                           |
| safety         | read                                                                                                                                                                                                                                                                                       |
| idempotent     | false                                                                                                                                                                                                                                                                                      |
| cli            | rta pdf inspect \<file> \[--max-mib \<int>\] \[--heap-mib \<int>\] \[--timeout \<duration>\]                                                                                                                                                                                               |
| mcp-tool       | pdf_inspect                                                                                                                                                                                                                                                                                |
| profiles       | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow pdf --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches                                                                                 |
| example        | rta pdf inspect '~/Documents/contract.pdf'   # a PDF at a glance                                                                                                                                                                                                                           |
| input:file     | path, required — the PDF to look at                                                                                                                                                                                                                                                        |
| input:max-mib  | int, group target, default 64, a value from 1 to 1024, local (never offered to MCP callers), from config plugins.pdf.max-mib — the largest PDF read, and the largest written, in MiB                                                                                                       |
| input:heap-mib | int, group target, default 1024, a value from 64 to 4096, local (never offered to MCP callers), from config plugins.pdf.heap-mib — the most memory PDFium may use, in MiB                                                                                                                  |
| input:timeout  | duration, group target, default 2m, a value from 1s to 1h, local (never offered to MCP callers), from config plugins.pdf.timeout — how long one call may take                                                                                                                              |
| set a key      | rta config set plugins.pdf.max-mib 64                                                                                                                                                                                                                                                      |
| action:v       | view → pdf.show, from this record, without a form                                                                                                                                                                                                                                          |
| action:t       | text → pdf.text, from this record, without a form                                                                                                                                                                                                                                          |
| dashboard      | not on the automatic dashboard — it needs to be told what to look at; \`rta dashboard add pdf.inspect --with file=…\` puts it there, re-run every 30s; \`rta dashboard add pdf.inspect --ask\`, or + on it in the TUI, puts one there that never runs by itself and asks for file on enter |

## pdf.merge

Writes the pages of `file`, then those of `with`, into the new PDF `out`. More than two is one call per file added, each joining the last result. Nothing already there is overwritten, the file is written readable by its owner only, and an encrypted PDF is refused, since its pages would be written without that protection.

| Field                | Value                                                                                                                                                                                                      |
|----------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | pdf.merge                                                                                                                                                                                                  |
| summary              | Join two PDFs, one after the other, into a new PDF                                                                                                                                                         |
| safety               | write                                                                                                                                                                                                      |
| idempotent           | true                                                                                                                                                                                                       |
| cli                  | rta pdf merge \<file> --with \<path> --out \<path> \[--max-mib \<int>\] \[--heap-mib \<int>\] \[--timeout \<duration>\]                                                                                    |
| mcp-tool             | pdf_merge                                                                                                                                                                                                  |
| grant required (mcp) | yes — a person must run \`rta grant allow pdf.merge\`, optionally naming one out                                                                                                                           |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow pdf --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example              | rta pdf merge '~/work/cover.pdf' --with '~/work/report.pdf' --out '~/work/full.pdf'   # a cover before a report                                                                                            |
| input:file           | path, required — the PDF whose pages come first                                                                                                                                                            |
| input:with           | path, required — the PDF whose pages follow                                                                                                                                                                |
| input:out            | path, required — the PDF to write; never overwritten                                                                                                                                                       |
| input:max-mib        | int, group target, default 64, a value from 1 to 1024, local (never offered to MCP callers), from config plugins.pdf.max-mib — the largest PDF read, and the largest written, in MiB                       |
| input:heap-mib       | int, group target, default 1024, a value from 64 to 4096, local (never offered to MCP callers), from config plugins.pdf.heap-mib — the most memory PDFium may use, in MiB                                  |
| input:timeout        | duration, group target, default 2m, a value from 1s to 1h, local (never offered to MCP callers), from config plugins.pdf.timeout — how long one call may take                                              |
| set a key            | rta config set plugins.pdf.max-mib 64                                                                                                                                                                      |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                               |

## pdf.rotate

Writes `file` into the new PDF `out` with the pages `pages` names (all, when it names none) turned `angle` degrees clockwise from where they are. Nothing already there is overwritten, the file is written readable by its owner only, and an encrypted PDF is refused, since its pages would be written without that protection.

| Field                | Value                                                                                                                                                                                                      |
|----------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | pdf.rotate                                                                                                                                                                                                 |
| summary              | Turn pages of a PDF a quarter, half or three quarters clockwise, into a new PDF                                                                                                                            |
| safety               | write                                                                                                                                                                                                      |
| idempotent           | true                                                                                                                                                                                                       |
| cli                  | rta pdf rotate \<file> \[--angle \<string>\] \[--pages \<string>\] --out \<path> \[--max-mib \<int>\] \[--heap-mib \<int>\] \[--timeout \<duration>\]                                                      |
| mcp-tool             | pdf_rotate                                                                                                                                                                                                 |
| grant required (mcp) | yes — a person must run \`rta grant allow pdf.rotate\`, optionally naming one out                                                                                                                          |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow pdf --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example              | rta pdf rotate '~/scans/letter.pdf' --angle 180 --pages 2 --out '~/scans/letter-fixed.pdf'   # a scanned page that came out upside down                                                                    |
| input:file           | path, required — the PDF to turn pages of                                                                                                                                                                  |
| input:angle          | string, default 90, one of: 90\|180\|270 — degrees clockwise                                                                                                                                               |
| input:pages          | string — the pages to turn, as "3" or "1-4,9"; all when empty                                                                                                                                              |
| input:out            | path, required — the PDF to write; never overwritten                                                                                                                                                       |
| input:max-mib        | int, group target, default 64, a value from 1 to 1024, local (never offered to MCP callers), from config plugins.pdf.max-mib — the largest PDF read, and the largest written, in MiB                       |
| input:heap-mib       | int, group target, default 1024, a value from 64 to 4096, local (never offered to MCP callers), from config plugins.pdf.heap-mib — the most memory PDFium may use, in MiB                                  |
| input:timeout        | duration, group target, default 2m, a value from 1s to 1h, local (never offered to MCP callers), from config plugins.pdf.timeout — how long one call may take                                              |
| set a key            | rta config set plugins.pdf.max-mib 64                                                                                                                                                                      |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                               |

## pdf.show

Draws one page of `file` as a picture, with what is filled in its forms and written over it. In the TUI `[` and `]` turn the pages, and `+` goes between the width of the screen and the whole page. In a pipe the answer is a PNG of the page. A scan is drawn as any other page, and a PDF that needs a password is refused.

| Field          | Value                                                                                                                                                                                                                                                                                |
|----------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id             | pdf.show                                                                                                                                                                                                                                                                             |
| summary        | Show a page of a PDF as it looks, drawn by PDFium in a WebAssembly sandbox                                                                                                                                                                                                           |
| safety         | read                                                                                                                                                                                                                                                                                 |
| idempotent     | true                                                                                                                                                                                                                                                                                 |
| cli            | rta pdf show \<file> \[--page \<int>\] \[--max-mib \<int>\] \[--heap-mib \<int>\] \[--timeout \<duration>\]                                                                                                                                                                          |
| mcp-tool       | none — for the person at the terminal, never an agent                                                                                                                                                                                                                                |
| profiles       | --profile \<name> runs this against a configured connection; \`only:\` in a profile's entry fences an input to the values it reaches                                                                                                                                                 |
| example        | rta pdf show '~/Documents/contract.pdf'   # the first page                                                                                                                                                                                                                           |
| example        | rta pdf show '~/Documents/contract.pdf' --page 3   # another one                                                                                                                                                                                                                     |
| input:file     | path, required — the PDF to show                                                                                                                                                                                                                                                     |
| input:page     | int, default 1, a value of at least 1 — the page to show, counted from 1                                                                                                                                                                                                             |
| input:max-mib  | int, group target, default 64, a value from 1 to 1024, local (never offered to MCP callers), from config plugins.pdf.max-mib — the largest PDF read, and the largest written, in MiB                                                                                                 |
| input:heap-mib | int, group target, default 1024, a value from 64 to 4096, local (never offered to MCP callers), from config plugins.pdf.heap-mib — the most memory PDFium may use, in MiB                                                                                                            |
| input:timeout  | duration, group target, default 2m, a value from 1s to 1h, local (never offered to MCP callers), from config plugins.pdf.timeout — how long one call may take                                                                                                                        |
| set a key      | rta config set plugins.pdf.max-mib 64                                                                                                                                                                                                                                                |
| dashboard      | not on the automatic dashboard — it needs to be told what to look at; \`rta dashboard add pdf.show --with file=…\` puts it there, re-run every 30s; \`rta dashboard add pdf.show --ask\`, or + on it in the TUI, puts one there that never runs by itself and asks for file on enter |

## pdf.text

Answers with the text of `file`, each page under a `--- page N ---` line, or of the pages `pages` names ("3", "1-4,9"). Text as the page lays it out, without images or formatting. A page that is a scanned image holds no text, and `pdf.inspect` says whether a PDF is one. A PDF that needs a password is refused. An answer longer than `max-kib` is refused rather than cut: `pages` reads part of it.

**Behind a grant naming the file, for what it discloses**: the answer is the document's content.

| Field                | Value                                                                                                                                                                                                      |
|----------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | pdf.text                                                                                                                                                                                                   |
| summary              | The text of a PDF, page by page, read by PDFium in a WebAssembly sandbox                                                                                                                                   |
| safety               | write                                                                                                                                                                                                      |
| idempotent           | true                                                                                                                                                                                                       |
| cli                  | rta pdf text \<file> \[--pages \<string>\] \[--max-kib \<int>\] \[--max-mib \<int>\] \[--heap-mib \<int>\] \[--timeout \<duration>\]                                                                       |
| mcp-tool             | pdf_text                                                                                                                                                                                                   |
| reveals              | the stored value itself, which becomes part of the caller's context; nothing is changed                                                                                                                    |
| grant required (mcp) | yes — a person must run \`rta grant allow pdf.text\`, optionally naming one file                                                                                                                           |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow pdf --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example              | rta pdf text '~/Documents/contract.pdf'   # a whole PDF                                                                                                                                                    |
| example              | rta pdf text '~/Documents/contract.pdf' --pages 3-4   # two pages of it                                                                                                                                    |
| input:file           | path, required — the PDF to read                                                                                                                                                                           |
| input:pages          | string — the pages to read, as "3" or "1-4,9"; all when empty                                                                                                                                              |
| input:max-kib        | int, default 512, a value from 1 to 8192, from config plugins.pdf.text.max-kib — the longest answer, in KiB; a longer one is refused, not cut                                                              |
| input:max-mib        | int, group target, default 64, a value from 1 to 1024, local (never offered to MCP callers), from config plugins.pdf.max-mib — the largest PDF read, and the largest written, in MiB                       |
| input:heap-mib       | int, group target, default 1024, a value from 64 to 4096, local (never offered to MCP callers), from config plugins.pdf.heap-mib — the most memory PDFium may use, in MiB                                  |
| input:timeout        | duration, group target, default 2m, a value from 1s to 1h, local (never offered to MCP callers), from config plugins.pdf.timeout — how long one call may take                                              |
| set a key            | rta config set plugins.pdf.text.max-kib 512                                                                                                                                                                |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this reveals a stored value                                                                                                                |
