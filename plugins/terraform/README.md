# terraform

Terraform and OpenTofu: outputs, state, and drift, read from a working directory

Asks for `aws`, `gcloud` — granted, or not, with `rta plugin access add terraform`.

Runs `terraform` (or the program the `binary` setting names), looked up on $PATH: `rta doctor` says whether it is found.

## Capabilities

| Capability               | Safety | Summary                                                                                          |
|--------------------------|--------|--------------------------------------------------------------------------------------------------|
| terraform.output.get     | write  | One output's value, as it is, sensitive or not, ready to hand to Helm or a values file           |
| terraform.output.list    | read   | The working directory's outputs, with every sensitive value withheld                             |
| terraform.overview       | read   | The working directory at a glance: tool version, workspace, resources and outputs                |
| terraform.plan.show      | write  | Whether the infrastructure matches the configuration: what a plan would change, and what drifted |
| terraform.state.list     | read   | Every resource the state tracks, by address                                                      |
| terraform.workspace.list | read   | The workspaces of the working directory, and which one is selected                               |

## Configuration

Under `plugins: terraform@<digest>:` in rta's configuration, or in a profile's `set:` but for `dir`, which a profile may neither set nor fence. An installed plugin's section is pinned to the artifact it is for, and `rta doctor` prints the exact line. The caller always wins, so a configured value is a default, never a lock. A profile can state a lock where it matters: its `only:` list fences an input to the values that connection reaches, and a call outside it is refused.

| Key    | Read By                                                                                                                              | Help                                                                               |
|--------|--------------------------------------------------------------------------------------------------------------------------------------|------------------------------------------------------------------------------------|
| binary | terraform.output.get, terraform.output.list, terraform.overview, terraform.plan.show, terraform.state.list, terraform.workspace.list | which tool to run: terraform or tofu, found on $PATH                               |
| dir    | terraform.output.get, terraform.output.list, terraform.overview, terraform.plan.show, terraform.state.list, terraform.workspace.list | the working directory — where terraform init was run; the current one when omitted |

## terraform.output.get

The value of one output and nothing else: a string without quotes, any other type as JSON, which is also YAML — so a Helm value set from it, or a values file made of it, takes it as it comes.

**Classified write for what it discloses, not what it changes**: an output marked sensitive comes back as stored, and an agent holding the grant has it in its context from then on. `terraform.output.list` names them without their values.

| Field                | Value                                                                                                                                                                                                            |
|----------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | terraform.output.get                                                                                                                                                                                             |
| summary              | One output's value, as it is, sensitive or not, ready to hand to Helm or a values file                                                                                                                           |
| safety               | write                                                                                                                                                                                                            |
| idempotent           | true                                                                                                                                                                                                             |
| cli                  | rta terraform output get \<name> \[--dir \<path>\] \[--binary \<string>\]                                                                                                                                        |
| mcp-tool             | terraform_output_get                                                                                                                                                                                             |
| reveals              | the stored value itself, which becomes part of the caller's context; nothing is changed                                                                                                                          |
| grant required (mcp) | yes — a person must run \`rta grant allow terraform.output.get\`, optionally naming one name                                                                                                                     |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow terraform --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example              | rta terraform output get db_host   # the database address                                                                                                                                                        |
| input:name           | string, required — the output to read                                                                                                                                                                            |
| input:dir            | path, local (never offered to MCP callers), from config plugins.terraform.dir — the working directory — where terraform init was run; the current one when omitted                                               |
| input:binary         | string, group target, default terraform, one of: terraform\|tofu, local (never offered to MCP callers), from config plugins.terraform.binary — which tool to run: terraform or tofu, found on $PATH              |
| set a key            | rta config set plugins.terraform.dir                                                                                                                                                                             |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this reveals a stored value                                                                                                                      |

## terraform.output.list

Each output's name, type and value, a long value cut at 120 characters. An output the configuration marks sensitive shows no value here: `terraform.output.get` returns one value whole, behind a grant naming it.

| Field        | Value                                                                                                                                                                                                            |
|--------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id           | terraform.output.list                                                                                                                                                                                            |
| summary      | The working directory's outputs, with every sensitive value withheld                                                                                                                                             |
| safety       | read                                                                                                                                                                                                             |
| idempotent   | true                                                                                                                                                                                                             |
| cli          | rta terraform output list \[--dir \<path>\] \[--binary \<string>\]                                                                                                                                               |
| mcp-tool     | terraform_output_list                                                                                                                                                                                            |
| profiles     | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow terraform --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:dir    | path, local (never offered to MCP callers), from config plugins.terraform.dir — the working directory — where terraform init was run; the current one when omitted                                               |
| input:binary | string, group target, default terraform, one of: terraform\|tofu, local (never offered to MCP callers), from config plugins.terraform.binary — which tool to run: terraform or tofu, found on $PATH              |
| set a key    | rta config set plugins.terraform.dir                                                                                                                                                                             |
| dashboard    | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add terraform.output.list\`, or + on it in the TUI, puts it there, re-run every 30s                                                 |

## terraform.overview

The first row, `status`, is the verdict: ok, or warn naming what could not be read, asking for the `init` the directory needs, or saying the workspace has no state: nothing was applied here, or this is not the directory or the workspace that was meant. A directory with no configuration in it is said to have none, and has no page. Then which directory it is and the workspace selected in it, how many resources the state tracks and how many outputs it has, the sensitive ones counted, and the tool with its version and whether a newer release is out.

**Whether the infrastructure drifted is not checked here**, and the `drift` row says so: finding out runs a plan, which is `terraform.plan.show`'s, behind a grant. In the TUI, `p` on the opened page opens it, with the directory of the page in its form. A tile leads with the directory's own name where its path is too long for it, and names no key.

| Field        | Value                                                                                                                                                                                                            |
|--------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id           | terraform.overview                                                                                                                                                                                               |
| summary      | The working directory at a glance: tool version, workspace, resources and outputs                                                                                                                                |
| safety       | read                                                                                                                                                                                                             |
| idempotent   | true                                                                                                                                                                                                             |
| cli          | rta terraform overview \[--dir \<path>\] \[--binary \<string>\] \[--detail\]                                                                                                                                     |
| mcp-tool     | terraform_overview                                                                                                                                                                                               |
| profiles     | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow terraform --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:dir    | path, local (never offered to MCP callers), from config plugins.terraform.dir — the working directory — where terraform init was run; the current one when omitted                                               |
| input:binary | string, group target, default terraform, one of: terraform\|tofu, local (never offered to MCP callers), from config plugins.terraform.binary — which tool to run: terraform or tofu, found on $PATH              |
| set a key    | rta config set plugins.terraform.dir                                                                                                                                                                             |
| action:p     | plan → terraform.plan.show                                                                                                                                                                                       |
| dashboard    | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add terraform.overview\`, or + on it in the TUI, puts it there, re-run every 5m                                                     |
| input:detail | bool, default false — full detailed view                                                                                                                                                                         |

## terraform.plan.show

Runs a plan without a lock and without saving it, and lists what it would create, update, replace or destroy, and what changed outside Terraform since the last apply. Nothing is applied, and nothing here can apply it.

**Behind a grant for what it runs, not what it changes**: a plan refreshes every resource through its provider with the credentials this machine holds, and runs whatever external data sources the configuration declares.

| Field                | Value                                                                                                                                                                                                            |
|----------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | terraform.plan.show                                                                                                                                                                                              |
| summary              | Whether the infrastructure matches the configuration: what a plan would change, and what drifted                                                                                                                 |
| safety               | write                                                                                                                                                                                                            |
| idempotent           | false                                                                                                                                                                                                            |
| cli                  | rta terraform plan show \[--dir \<path>\] \[--binary \<string>\]                                                                                                                                                 |
| mcp-tool             | terraform_plan_show                                                                                                                                                                                              |
| grant required (mcp) | yes — a person must run \`rta grant allow terraform.plan.show\`                                                                                                                                                  |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow terraform --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:dir            | path, local (never offered to MCP callers), from config plugins.terraform.dir — the working directory — where terraform init was run; the current one when omitted                                               |
| input:binary         | string, group target, default terraform, one of: terraform\|tofu, local (never offered to MCP callers), from config plugins.terraform.binary — which tool to run: terraform or tofu, found on $PATH              |
| set a key            | rta config set plugins.terraform.dir                                                                                                                                                                             |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                     |

## terraform.state.list

Each resource address the state holds, with its type and module, as `terraform state list` prints them. Names only: no attribute of any resource is read.

| Field        | Value                                                                                                                                                                                                            |
|--------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id           | terraform.state.list                                                                                                                                                                                             |
| summary      | Every resource the state tracks, by address                                                                                                                                                                      |
| safety       | read                                                                                                                                                                                                             |
| idempotent   | true                                                                                                                                                                                                             |
| cli          | rta terraform state list \[--filter \<string>\] \[--dir \<path>\] \[--binary \<string>\]                                                                                                                         |
| mcp-tool     | terraform_state_list                                                                                                                                                                                             |
| profiles     | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow terraform --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:filter | string — only addresses containing this text                                                                                                                                                                     |
| input:dir    | path, local (never offered to MCP callers), from config plugins.terraform.dir — the working directory — where terraform init was run; the current one when omitted                                               |
| input:binary | string, group target, default terraform, one of: terraform\|tofu, local (never offered to MCP callers), from config plugins.terraform.binary — which tool to run: terraform or tofu, found on $PATH              |
| set a key    | rta config set plugins.terraform.dir                                                                                                                                                                             |
| dashboard    | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add terraform.state.list\`, or + on it in the TUI, puts it there, re-run every 30s                                                  |

## terraform.workspace.list

Each workspace the backend holds, with the selected one marked: every other read here is of the selected workspace's state, so this is how to tell which environment an answer came from.

| Field        | Value                                                                                                                                                                                                            |
|--------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id           | terraform.workspace.list                                                                                                                                                                                         |
| summary      | The workspaces of the working directory, and which one is selected                                                                                                                                               |
| safety       | read                                                                                                                                                                                                             |
| idempotent   | true                                                                                                                                                                                                             |
| cli          | rta terraform workspace list \[--dir \<path>\] \[--binary \<string>\]                                                                                                                                            |
| mcp-tool     | terraform_workspace_list                                                                                                                                                                                         |
| profiles     | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow terraform --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:dir    | path, local (never offered to MCP callers), from config plugins.terraform.dir — the working directory — where terraform init was run; the current one when omitted                                               |
| input:binary | string, group target, default terraform, one of: terraform\|tofu, local (never offered to MCP callers), from config plugins.terraform.binary — which tool to run: terraform or tofu, found on $PATH              |
| set a key    | rta config set plugins.terraform.dir                                                                                                                                                                             |
| dashboard    | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add terraform.workspace.list\`, or + on it in the TUI, puts it there, re-run every 30s                                              |
