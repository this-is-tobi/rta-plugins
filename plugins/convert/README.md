# convert

Documents converted with pandoc, held to the one file: Word, OpenDocument, EPUB, HTML to Markdown and back

Runs `pandoc` (or the program the `pandoc` setting names), looked up on $PATH: `rta doctor` says whether it is found.

## Capabilities

| Capability       | Safety | Summary                                                                                                 |
|------------------|--------|---------------------------------------------------------------------------------------------------------|
| convert.doc      | write  | Convert a document into a new file named for its format: docx, odt, epub, pptx, html, Markdown and more |
| convert.overview | read   | Which pandoc converts here, the formats it reads and writes, and the limits it runs within              |
| convert.text     | write  | A document's content as Markdown or another text format: docx, odt, epub, pptx, xlsx, html and more     |

## Configuration

Under `plugins: convert@<digest>:` in rta's configuration, or in a profile's `set:`. An installed plugin's section is pinned to the artifact it is for, and `rta doctor` prints the exact line. The caller always wins, so a configured value is a default, never a lock. A profile can state a lock where it matters: its `only:` list fences an input to the values that connection reaches, and a call outside it is refused.

| Key          | Read By                                     | Help                                                            |
|--------------|---------------------------------------------|-----------------------------------------------------------------|
| heap-mib     | convert.doc, convert.overview, convert.text | the most memory pandoc may use, in MiB                          |
| max-mib      | convert.doc, convert.overview, convert.text | the largest document read, and the largest file written, in MiB |
| pandoc       | convert.doc, convert.overview, convert.text | the pandoc program: a name on $PATH, or its path                |
| text.max-kib | convert.text                                | the longest answer, in KiB; a longer one is refused, not cut    |
| timeout      | convert.doc, convert.overview, convert.text | how long one conversion may take                                |

## convert.doc

Converts `file` into `out`, whose extension names the format written: .docx, .odt, .epub, .pptx, .rtf, .html, .md, .rst, .org, .adoc, .tex, .typ, .wiki, .txt or .ipynb — or `to` names it. The format read is the one `file`'s extension names, or `from`. No PDF: pandoc makes one by running a TeX engine, which its sandbox does not hold; a .docx, .odt or .html prints to one.

A file or URL the document names — an image, an include — is not read, since pandoc runs in its sandbox, and the receipt names each one left out. Nothing already there is overwritten, and the file is written readable by its owner only.

| Field                | Value                                                                                                                                                                                                                                                         |
|----------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | convert.doc                                                                                                                                                                                                                                                   |
| summary              | Convert a document into a new file named for its format: docx, odt, epub, pptx, html, Markdown and more                                                                                                                                                       |
| safety               | write                                                                                                                                                                                                                                                         |
| idempotent           | true                                                                                                                                                                                                                                                          |
| cli                  | rta convert doc \<file> --out \<path> \[--from \<string>\] \[--to \<string>\] \[--pandoc \<string>\] \[--max-mib \<int>\] \[--heap-mib \<int>\] \[--timeout \<duration>\]                                                                                     |
| mcp-tool             | convert_doc                                                                                                                                                                                                                                                   |
| grant required (mcp) | yes — a person must run \`rta grant allow convert.doc\`, optionally naming one out                                                                                                                                                                            |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow convert --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches                                                |
| example              | rta convert doc '~/work/report.md' --out '~/work/report.docx'   # Markdown into a Word file                                                                                                                                                                   |
| input:file           | path, required — the document to convert                                                                                                                                                                                                                      |
| input:out            | path, required — the file to write, named for its format; never overwritten                                                                                                                                                                                   |
| input:from           | string, default auto, one of: auto\|docx\|odt\|epub\|pptx\|xlsx\|rtf\|html\|markdown\|gfm\|commonmark\|rst\|org\|asciidoc\|latex\|typst\|mediawiki\|textile\|djot\|docbook\|jats\|ipynb\|fb2\|opml\|csv\|tsv — what the document is; auto reads its extension |
| input:to             | string, default auto, one of: auto\|markdown\|commonmark\|plain\|html\|rst\|org\|asciidoc\|latex\|typst\|mediawiki\|jira\|docx\|odt\|epub\|pptx\|rtf\|ipynb — the format to write; auto reads out's extension                                                 |
| input:pandoc         | string, group target, default pandoc, local (never offered to MCP callers), from config plugins.convert.pandoc — the pandoc program: a name on $PATH, or its path                                                                                             |
| input:max-mib        | int, group target, default 64, a value from 1 to 4096, local (never offered to MCP callers), from config plugins.convert.max-mib — the largest document read, and the largest file written, in MiB                                                            |
| input:heap-mib       | int, group target, default 1024, a value from 64 to 65536, local (never offered to MCP callers), from config plugins.convert.heap-mib — the most memory pandoc may use, in MiB                                                                                |
| input:timeout        | duration, group target, default 2m, a value from 1s to 1h, local (never offered to MCP callers), from config plugins.convert.timeout — how long one conversion may take                                                                                       |
| set a key            | rta config set plugins.convert.pandoc pandoc                                                                                                                                                                                                                  |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                                                                  |

## convert.overview

| Field          | Value                                                                                                                                                                                                          |
|----------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id             | convert.overview                                                                                                                                                                                               |
| summary        | Which pandoc converts here, the formats it reads and writes, and the limits it runs within                                                                                                                     |
| safety         | read                                                                                                                                                                                                           |
| idempotent     | false                                                                                                                                                                                                          |
| cli            | rta convert overview \[--pandoc \<string>\] \[--max-mib \<int>\] \[--heap-mib \<int>\] \[--timeout \<duration>\]                                                                                               |
| mcp-tool       | convert_overview                                                                                                                                                                                               |
| profiles       | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow convert --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:pandoc   | string, group target, default pandoc, local (never offered to MCP callers), from config plugins.convert.pandoc — the pandoc program: a name on $PATH, or its path                                              |
| input:max-mib  | int, group target, default 64, a value from 1 to 4096, local (never offered to MCP callers), from config plugins.convert.max-mib — the largest document read, and the largest file written, in MiB             |
| input:heap-mib | int, group target, default 1024, a value from 64 to 65536, local (never offered to MCP callers), from config plugins.convert.heap-mib — the most memory pandoc may use, in MiB                                 |
| input:timeout  | duration, group target, default 2m, a value from 1s to 1h, local (never offered to MCP callers), from config plugins.convert.timeout — how long one conversion may take                                        |
| set a key      | rta config set plugins.convert.pandoc pandoc                                                                                                                                                                   |
| dashboard      | this plugin's automatic tile, re-run every 30s                                                                                                                                                                 |

## convert.text

Reads `file` — Word, OpenDocument, EPUB, PowerPoint, Excel, RTF, HTML, a notebook, LaTeX and the other formats `from` lists, known by the file's extension — and answers with its content as GitHub Markdown, or as the text format `to` names. Images are left out, as references; a file or URL the document names (an include, a stylesheet) is not read, since pandoc runs in its sandbox. An answer longer than `max-kib` is refused rather than cut: `convert.doc` writes the whole of it to a file.

**Behind a grant naming the file, for what it discloses**: the answer is the document's content.

| Field                | Value                                                                                                                                                                                                                                                         |
|----------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | convert.text                                                                                                                                                                                                                                                  |
| summary              | A document's content as Markdown or another text format: docx, odt, epub, pptx, xlsx, html and more                                                                                                                                                           |
| safety               | write                                                                                                                                                                                                                                                         |
| idempotent           | true                                                                                                                                                                                                                                                          |
| cli                  | rta convert text \<file> \[--from \<string>\] \[--to \<string>\] \[--max-kib \<int>\] \[--pandoc \<string>\] \[--max-mib \<int>\] \[--heap-mib \<int>\] \[--timeout \<duration>\]                                                                             |
| mcp-tool             | convert_text                                                                                                                                                                                                                                                  |
| reveals              | the stored value itself, which becomes part of the caller's context; nothing is changed                                                                                                                                                                       |
| grant required (mcp) | yes — a person must run \`rta grant allow convert.text\`, optionally naming one file                                                                                                                                                                          |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow convert --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches                                                |
| example              | rta convert text '~/Documents/report.docx'   # a Word file as Markdown                                                                                                                                                                                        |
| input:file           | path, required — the document to read                                                                                                                                                                                                                         |
| input:from           | string, default auto, one of: auto\|docx\|odt\|epub\|pptx\|xlsx\|rtf\|html\|markdown\|gfm\|commonmark\|rst\|org\|asciidoc\|latex\|typst\|mediawiki\|textile\|djot\|docbook\|jats\|ipynb\|fb2\|opml\|csv\|tsv — what the document is; auto reads its extension |
| input:to             | string, default markdown, one of: markdown\|commonmark\|plain\|html\|rst\|org\|asciidoc\|latex\|typst\|mediawiki\|jira — the text format to answer in                                                                                                         |
| input:max-kib        | int, default 512, a value from 1 to 8192, from config plugins.convert.text.max-kib — the longest answer, in KiB; a longer one is refused, not cut                                                                                                             |
| input:pandoc         | string, group target, default pandoc, local (never offered to MCP callers), from config plugins.convert.pandoc — the pandoc program: a name on $PATH, or its path                                                                                             |
| input:max-mib        | int, group target, default 64, a value from 1 to 4096, local (never offered to MCP callers), from config plugins.convert.max-mib — the largest document read, and the largest file written, in MiB                                                            |
| input:heap-mib       | int, group target, default 1024, a value from 64 to 65536, local (never offered to MCP callers), from config plugins.convert.heap-mib — the most memory pandoc may use, in MiB                                                                                |
| input:timeout        | duration, group target, default 2m, a value from 1s to 1h, local (never offered to MCP callers), from config plugins.convert.timeout — how long one conversion may take                                                                                       |
| set a key            | rta config set plugins.convert.text.max-kib 512                                                                                                                                                                                                               |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this reveals a stored value                                                                                                                                                                   |
