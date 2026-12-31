# docker

Containers, images and volumes: what is running, what is stale, and the daily tidy-up

Runs `docker`, looked up on $PATH: `rta doctor` says whether it is found.

## Capabilities

| Capability               | Safety      | Summary                                                                           |
|--------------------------|-------------|-----------------------------------------------------------------------------------|
| docker.container.env     | write       | The environment variables one container was started with                          |
| docker.container.inspect | write       | Everything the daemon knows about one container                                   |
| docker.container.list    | read        | Containers, with state, health, ports and age                                     |
| docker.container.log     | write       | The last lines one container printed                                              |
| docker.container.restart | write       | Restart a container                                                               |
| docker.container.rm      | destructive | Remove a container                                                                |
| docker.container.show    | read        | One container: how it is doing and why, what it uses, and what it is connected to |
| docker.container.stop    | write       | Stop a running container                                                          |
| docker.image.list        | read        | Images, with size and age                                                         |
| docker.overview          | read        | One daemon at a glance: its verdict, what is unhealthy, where the disk went       |
| docker.volume.list       | read        | Volumes, the biggest first, with the containers that use them                     |

## Configuration

Under `plugins: docker@<digest>:` in rta's configuration, or in a profile's `set:`. An installed plugin's section is pinned to the artifact it is for, and `rta doctor` prints the exact line. The caller always wins, so a configured value is a default, never a lock. A profile can state a lock where it matters: its `only:` list fences an input to the values that connection reaches, and a call outside it is refused.

| Key                 | Read By                                                                                                                                                                                                                                          | Help                                                                                          |
|---------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|-----------------------------------------------------------------------------------------------|
| all                 | docker.container.list                                                                                                                                                                                                                            | include stopped containers                                                                    |
| container.log.lines | docker.container.log                                                                                                                                                                                                                             | how many lines from the end                                                                   |
| context             | docker.container.env, docker.container.inspect, docker.container.list, docker.container.log, docker.container.restart, docker.container.rm, docker.container.show, docker.container.stop, docker.image.list, docker.overview, docker.volume.list | docker context to use — the current one when omitted, or \`default\` where a sandbox hides it |
| host                | docker.container.env, docker.container.inspect, docker.container.list, docker.container.log, docker.container.restart, docker.container.rm, docker.container.show, docker.container.stop, docker.image.list, docker.overview, docker.volume.list | daemon address, e.g. unix:///var/run/docker.sock — the CLI's own default when omitted         |

## docker.container.env

Every variable the container sets, with its value as set — the image's own, every `-e` and every compose-file value.

**The values come back as set, on every surface** — none of it masked, and an agent holding a grant for the container has them in its context from then on. docker.container.inspect shows the names and masks the values, and costs none of this.

**Classified write for what it discloses, not what it changes.** A container's environment carries plaintext credentials by convention, and deciding which variables are secret by their names is a guess, not a rule, so the consent is given once, for the container.

| Field                | Value                                                                                                                                                                                                         |
|----------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | docker.container.env                                                                                                                                                                                          |
| summary              | The environment variables one container was started with                                                                                                                                                      |
| safety               | write                                                                                                                                                                                                         |
| idempotent           | true                                                                                                                                                                                                          |
| cli                  | rta docker container env \<container> \[--host \<string>\] \[--context \<string>\]                                                                                                                            |
| mcp-tool             | docker_container_env                                                                                                                                                                                          |
| reveals              | the stored value itself, which becomes part of the caller's context; nothing is changed                                                                                                                       |
| grant required (mcp) | yes — a person must run \`rta grant allow docker.container.env\`, optionally naming one container                                                                                                             |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow docker --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example              | rta docker container env web   # the variables one container was started with                                                                                                                                 |
| input:container      | string, required, completes — the container whose environment to read                                                                                                                                         |
| input:host           | string, group network, local (never offered to MCP callers), from config plugins.docker.host — daemon address, e.g. unix:///var/run/docker.sock — the CLI's own default when omitted                          |
| input:context        | string, group network, local (never offered to MCP callers), from config plugins.docker.context — docker context to use — the current one when omitted, or \`default\` where a sandbox hides it               |
| set a key            | rta config set plugins.docker.host \<value>                                                                                                                                                                   |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this reveals a stored value                                                                                                                   |

## docker.container.inspect

Image, command, state, restart policy, mounts, networks and environment. **Write rather than Read, and it needs a grant**, because the command a container was started with carries credentials passed as arguments often enough that no filter on it can be trusted, and rta would rather ask than guess wrong once.

**Environment values come back masked (••••••), on every surface.** The names are shown and every value is marked as secret, so what the result tells you is which variables a container sets, not what they are set to. docker.container.env returns them, under a grant of its own that names the container.

| Field                | Value                                                                                                                                                                                                         |
|----------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | docker.container.inspect                                                                                                                                                                                      |
| summary              | Everything the daemon knows about one container                                                                                                                                                               |
| safety               | write                                                                                                                                                                                                         |
| idempotent           | true                                                                                                                                                                                                          |
| cli                  | rta docker container inspect \<container> \[--host \<string>\] \[--context \<string>\]                                                                                                                        |
| mcp-tool             | docker_container_inspect                                                                                                                                                                                      |
| grant required (mcp) | yes — a person must run \`rta grant allow docker.container.inspect\`, optionally naming one container                                                                                                         |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow docker --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example              | rta docker container inspect web   # one container in full                                                                                                                                                    |
| input:container      | string, required, completes — the container to inspect                                                                                                                                                        |
| input:host           | string, group network, local (never offered to MCP callers), from config plugins.docker.host — daemon address, e.g. unix:///var/run/docker.sock — the CLI's own default when omitted                          |
| input:context        | string, group network, local (never offered to MCP callers), from config plugins.docker.context — docker context to use — the current one when omitted, or \`default\` where a sandbox hides it               |
| set a key            | rta config set plugins.docker.host \<value>                                                                                                                                                                   |
| action:v             | reveal → docker.container.env, from this record, once a line saying what it does is confirmed                                                                                                                 |
| action:L             | log → docker.container.log, from this record, without a form                                                                                                                                                  |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                  |

## docker.container.list

Running containers by default; `all` includes the stopped ones, which is usually what somebody wants before a tidy-up. Health is shown separately from state because a container can be up and failing its own healthcheck.

| Field         | Value                                                                                                                                                                                                         |
|---------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id            | docker.container.list                                                                                                                                                                                         |
| summary       | Containers, with state, health, ports and age                                                                                                                                                                 |
| safety        | read                                                                                                                                                                                                          |
| idempotent    | true                                                                                                                                                                                                          |
| cli           | rta docker container list \[--all\] \[--host \<string>\] \[--context \<string>\]                                                                                                                              |
| mcp-tool      | docker_container_list                                                                                                                                                                                         |
| profiles      | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow docker --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example       | rta docker container list --all   # every container, stopped ones too                                                                                                                                         |
| input:all     | bool, from config plugins.docker.all — include stopped containers                                                                                                                                             |
| input:host    | string, group network, local (never offered to MCP callers), from config plugins.docker.host — daemon address, e.g. unix:///var/run/docker.sock — the CLI's own default when omitted                          |
| input:context | string, group network, local (never offered to MCP callers), from config plugins.docker.context — docker context to use — the current one when omitted, or \`default\` where a sandbox hides it               |
| set a key     | rta config set plugins.docker.all true                                                                                                                                                                        |
| action:enter  | show → docker.container.show, from the row, without a form, container read from "name"                                                                                                                        |
| action:R      | restart → docker.container.restart, from the row, once a line saying what it does is confirmed, container read from "name"                                                                                    |
| action:X      | stop → docker.container.stop, from the row, once a line saying what it does is confirmed, container read from "name"                                                                                          |
| action:i      | inspect → docker.container.inspect, from the row, container read from "name"                                                                                                                                  |
| action:L      | log → docker.container.log, from the row, without a form, container read from "name"                                                                                                                          |
| action:x      | remove → docker.container.rm, from the row, without a form, once a page showing the call is confirmed, container read from "name"                                                                             |
| toggle:A      | stopped too — flips --all and runs again                                                                                                                                                                      |
| dashboard     | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add docker.container.list\`, or + on it in the TUI, puts it there, re-run every 30s                                              |

## docker.container.log

The end of what one container printed: its last `lines` lines, and no line older than `since` when that is given. Docker keeps one log for all the runs of a container, so what it said before it was last restarted is in it too. The log is read once and never followed, and the last 4.0 MiB is held of one.

**stdout and stderr are one log here**, in the order docker received them: which of the two a line was written to is not kept, and the answer says so. A container with a terminal has only the one. An empty log says why it may be, and a container whose log docker does not keep, its logging driver being `none` or one docker cannot read back, is an error that names the driver.

**Behind a grant naming the container, for what it discloses**: a log holds whatever the program printed.

| Field                | Value                                                                                                                                                                                                         |
|----------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | docker.container.log                                                                                                                                                                                          |
| summary              | The last lines one container printed                                                                                                                                                                          |
| safety               | write                                                                                                                                                                                                         |
| idempotent           | true                                                                                                                                                                                                          |
| cli                  | rta docker container log \<container> \[--since \<duration>\] \[--lines \<int>\] \[--host \<string>\] \[--context \<string>\]                                                                                 |
| mcp-tool             | docker_container_log                                                                                                                                                                                          |
| grant required (mcp) | yes — a person must run \`rta grant allow docker.container.log\`, optionally naming one container                                                                                                             |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow docker --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example              | rta docker container log web   # the end of a container's log                                                                                                                                                 |
| example              | rta docker container log web --since 15m --lines 1000   # the last quarter of an hour                                                                                                                         |
| input:container      | string, required, completes — the container whose log to read                                                                                                                                                 |
| input:since          | duration, a value of at least 1s — only what was printed in the last while, such as 10m or 2h                                                                                                                 |
| input:lines          | int, default 100, a value from 1 to 5000, from config plugins.docker.container.log.lines — how many lines from the end                                                                                        |
| input:host           | string, group network, local (never offered to MCP callers), from config plugins.docker.host — daemon address, e.g. unix:///var/run/docker.sock — the CLI's own default when omitted                          |
| input:context        | string, group network, local (never offered to MCP callers), from config plugins.docker.context — docker context to use — the current one when omitted, or \`default\` where a sandbox hides it               |
| set a key            | rta config set plugins.docker.container.log.lines 100                                                                                                                                                         |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                  |

## docker.container.restart

Stop then start, keeping the container's id, volumes and configuration. What it does lose is whatever was only in the process's memory and whatever was written outside a volume.

| Field                | Value                                                                                                                                                                                                         |
|----------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | docker.container.restart                                                                                                                                                                                      |
| summary              | Restart a container                                                                                                                                                                                           |
| safety               | write                                                                                                                                                                                                         |
| idempotent           | false                                                                                                                                                                                                         |
| cli                  | rta docker container restart \<container> \[--host \<string>\] \[--context \<string>\]                                                                                                                        |
| mcp-tool             | docker_container_restart                                                                                                                                                                                      |
| grant required (mcp) | yes — a person must run \`rta grant allow docker.container.restart\`, optionally naming one container                                                                                                         |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow docker --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example              | rta docker container restart web   # restart one container                                                                                                                                                    |
| input:container      | string, required, completes — the container to restart                                                                                                                                                        |
| input:host           | string, group network, local (never offered to MCP callers), from config plugins.docker.host — daemon address, e.g. unix:///var/run/docker.sock — the CLI's own default when omitted                          |
| input:context        | string, group network, local (never offered to MCP callers), from config plugins.docker.context — docker context to use — the current one when omitted, or \`default\` where a sandbox hides it               |
| set a key            | rta config set plugins.docker.host \<value>                                                                                                                                                                   |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                  |
| flash                | answers with a confirmation the launching view shows on its footer                                                                                                                                            |

## docker.container.rm

Deletes the container and its writable layer — everything written inside it that was not on a volume is gone, and it does not come back. Named volumes survive; anonymous ones do not unless the daemon is asked to keep them, and this does not ask. A stopped container is required: this deliberately offers no `force`, because "remove" and "kill first, then remove" are two decisions and only one of them was made here.

| Field                | Value                                                                                                                                                                                                         |
|----------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | docker.container.rm                                                                                                                                                                                           |
| summary              | Remove a container                                                                                                                                                                                            |
| safety               | destructive                                                                                                                                                                                                   |
| idempotent           | false                                                                                                                                                                                                         |
| cli                  | rta docker container rm \<container> \[--host \<string>\] \[--context \<string>\]                                                                                                                             |
| mcp-tool             | docker_container_rm                                                                                                                                                                                           |
| grant required (mcp) | yes — a person must run \`rta grant allow docker.container.rm\`, optionally naming one container                                                                                                              |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow docker --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example              | rta docker container rm web   # remove a container that is already stopped                                                                                                                                    |
| input:container      | string, required, completes — the container to remove — it must be stopped                                                                                                                                    |
| input:host           | string, group network, local (never offered to MCP callers), from config plugins.docker.host — daemon address, e.g. unix:///var/run/docker.sock — the CLI's own default when omitted                          |
| input:context        | string, group network, local (never offered to MCP callers), from config plugins.docker.context — docker context to use — the current one when omitted, or \`default\` where a sandbox hides it               |
| set a key            | rta config set plugins.docker.host \<value>                                                                                                                                                                   |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                  |
| flash                | answers with a confirmation the launching view shows on its footer                                                                                                                                            |

## docker.container.show

The first row, `status`, is graded as docker.container.list grades the state and the health of a container, and warn, as docker.overview has it, for a running one that docker restarted within the last ten minutes or killed a process of for memory. `why` is what there is to say of one that is not well, in a sentence: the code it exited with, that it was killed for want of memory, what kept docker from starting it, how many health checks it failed in a row, how often it was restarted. Then since when, its image and whether the tag of it names another one by now, its compose project and service, restart policy, published ports, networks with its address on each, and its limits of cpu and memory: `none` is a container that can take all the host has. Then what a running one uses, as `docker stats` counts it, and what is mounted where, a volume by its name.

**The command, the arguments, the environment, the labels but those two of compose, and what a health check printed are left out**: they hold passwords often enough, and this read asks for no grant. So are the folder of the host behind a bind mount and docker's own words on a start that failed, which can quote the command. docker.container.inspect shows the command and the folders, behind a grant.

Two calls of docker, the container and the image its tag names, and a third beside the second for a running one. That one takes a second or two, since a share of the cpu is measured between two moments, and when it does not come in time the page is shown without it and says so.

| Field           | Value                                                                                                                                                                                                                                                                                                           |
|-----------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id              | docker.container.show                                                                                                                                                                                                                                                                                           |
| summary         | One container: how it is doing and why, what it uses, and what it is connected to                                                                                                                                                                                                                               |
| safety          | read                                                                                                                                                                                                                                                                                                            |
| idempotent      | true                                                                                                                                                                                                                                                                                                            |
| cli             | rta docker container show \<container> \[--host \<string>\] \[--context \<string>\]                                                                                                                                                                                                                             |
| mcp-tool        | docker_container_show                                                                                                                                                                                                                                                                                           |
| profiles        | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow docker --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches                                                                                                   |
| example         | rta docker container show web   # how one container is doing                                                                                                                                                                                                                                                    |
| input:container | string, required, completes — the container to show                                                                                                                                                                                                                                                             |
| input:host      | string, group network, local (never offered to MCP callers), from config plugins.docker.host — daemon address, e.g. unix:///var/run/docker.sock — the CLI's own default when omitted                                                                                                                            |
| input:context   | string, group network, local (never offered to MCP callers), from config plugins.docker.context — docker context to use — the current one when omitted, or \`default\` where a sandbox hides it                                                                                                                 |
| set a key       | rta config set plugins.docker.host \<value>                                                                                                                                                                                                                                                                     |
| action:R        | restart → docker.container.restart, from this record, once a line saying what it does is confirmed                                                                                                                                                                                                              |
| action:X        | stop → docker.container.stop, from this record, once a line saying what it does is confirmed                                                                                                                                                                                                                    |
| action:i        | inspect → docker.container.inspect, from this record                                                                                                                                                                                                                                                            |
| action:L        | log → docker.container.log, from this record, without a form                                                                                                                                                                                                                                                    |
| action:x        | remove → docker.container.rm, from this record, without a form, once a page showing the call is confirmed                                                                                                                                                                                                       |
| dashboard       | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add docker.container.show --with container=…\` puts it there, re-run every 30s; \`rta dashboard add docker.container.show --ask\`, or + on it in the TUI, puts one there that never runs by itself and asks for container on enter |

## docker.container.stop

Sends SIGTERM and gives the container time to exit before the daemon kills it. Reversible — `docker start` brings it back with the same id, disk and configuration — which is why this is Write and not Destructive. Except for a container started to remove itself when it stops (AutoRemove), which the daemon removes: the preview and the receipt say so, and an agent is refused it, as it is any stop of a container docker could not first be asked about. A container that is not running is left as it is, and the answer says so.

| Field                | Value                                                                                                                                                                                                         |
|----------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | docker.container.stop                                                                                                                                                                                         |
| summary              | Stop a running container                                                                                                                                                                                      |
| safety               | write                                                                                                                                                                                                         |
| idempotent           | true                                                                                                                                                                                                          |
| cli                  | rta docker container stop \<container> \[--host \<string>\] \[--context \<string>\]                                                                                                                           |
| mcp-tool             | docker_container_stop                                                                                                                                                                                         |
| grant required (mcp) | yes — a person must run \`rta grant allow docker.container.stop\`, optionally naming one container                                                                                                            |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow docker --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example              | rta docker container stop web   # stop one container                                                                                                                                                          |
| input:container      | string, required, completes — the container to stop                                                                                                                                                           |
| input:host           | string, group network, local (never offered to MCP callers), from config plugins.docker.host — daemon address, e.g. unix:///var/run/docker.sock — the CLI's own default when omitted                          |
| input:context        | string, group network, local (never offered to MCP callers), from config plugins.docker.context — docker context to use — the current one when omitted, or \`default\` where a sandbox hides it               |
| set a key            | rta config set plugins.docker.host \<value>                                                                                                                                                                   |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                  |
| flash                | answers with a confirmation the launching view shows on its footer                                                                                                                                            |

## docker.image.list

What is on this machine's disk. Dangling images — the untagged leftovers of a rebuild — are marked, since they are usually the answer to "where did my disk go".

| Field         | Value                                                                                                                                                                                                         |
|---------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id            | docker.image.list                                                                                                                                                                                             |
| summary       | Images, with size and age                                                                                                                                                                                     |
| safety        | read                                                                                                                                                                                                          |
| idempotent    | true                                                                                                                                                                                                          |
| cli           | rta docker image list \[--host \<string>\] \[--context \<string>\]                                                                                                                                            |
| mcp-tool      | docker_image_list                                                                                                                                                                                             |
| profiles      | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow docker --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:host    | string, group network, local (never offered to MCP callers), from config plugins.docker.host — daemon address, e.g. unix:///var/run/docker.sock — the CLI's own default when omitted                          |
| input:context | string, group network, local (never offered to MCP callers), from config plugins.docker.context — docker context to use — the current one when omitted, or \`default\` where a sandbox hides it               |
| set a key     | rta config set plugins.docker.host \<value>                                                                                                                                                                   |
| dashboard     | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add docker.image.list\`, or + on it in the TUI, puts it there, re-run every 30s                                                  |

## docker.overview

The first row, `status`, is the verdict: ok, or warn or fail with the worst facts in a few words. Fail is a container failing its healthcheck, restarting or dead; warn is one that exited with a code other than 0 within the last day, one that is paused or was created within the day and not started, one the daemon restarted within the last ten minutes or killed a process of for memory, and a disk the daemon would not report. Then how many containers are running of those that exist, with the one-shots that exited cleanly (code 0) counted and not named; the problems, the unhealthy and the restarting first, then those that exited non-zero within the last day with the exit code and how long ago, read from their status text, then the rest, six at most. A crash loop is caught while the container runs, and an OOM kill said, from one `docker inspect` of the containers that are up, which selects the restart count, the OOM flag and the start time and nothing else. An exit, or a container never started, that is older than a day is counted beside the containers and neither named nor graded; and where the disk went, from one `docker system df`: images, volumes and build cache, the largest first, and how much of them is reclaimable. Adding up the size of every volume takes the daemon seconds on a host with many, so a tile of it is re-run every 2 minutes at most, a floor a configuration can lengthen and not shorten. A daemon that does not answer is the verdict, with why and what to check; a machine without the docker command has none to give one on, and that is an error. With `detail`: the images (a count and the leftovers of a rebuild, from `image ls`, which the compact answer does not run), every container not running or not healthy, the one-shots included, the disk usage by kind, and the largest images.

| Field                     | Value                                                                                                                                                                                                         |
|---------------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                        | docker.overview                                                                                                                                                                                               |
| summary                   | One daemon at a glance: its verdict, what is unhealthy, where the disk went                                                                                                                                   |
| safety                    | read                                                                                                                                                                                                          |
| idempotent                | true                                                                                                                                                                                                          |
| cli                       | rta docker overview \[--host \<string>\] \[--context \<string>\] \[--detail\]                                                                                                                                 |
| mcp-tool                  | docker_overview                                                                                                                                                                                               |
| profiles                  | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow docker --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:host                | string, group network, local (never offered to MCP callers), from config plugins.docker.host — daemon address, e.g. unix:///var/run/docker.sock — the CLI's own default when omitted                          |
| input:context             | string, group network, local (never offered to MCP callers), from config plugins.docker.context — docker context to use — the current one when omitted, or \`default\` where a sandbox hides it               |
| set a key                 | rta config set plugins.docker.host \<value>                                                                                                                                                                   |
| action:enter (containers) | show → docker.container.show, from a row of section containers, without a form, container read from "name"                                                                                                    |
| action:R (containers)     | restart → docker.container.restart, from a row of section containers, once a line saying what it does is confirmed, container read from "name"                                                                |
| action:X (containers)     | stop → docker.container.stop, from a row of section containers, once a line saying what it does is confirmed, container read from "name"                                                                      |
| action:i (containers)     | inspect → docker.container.inspect, from a row of section containers, container read from "name"                                                                                                              |
| action:L (containers)     | log → docker.container.log, from a row of section containers, without a form, container read from "name"                                                                                                      |
| action:x (containers)     | remove → docker.container.rm, from a row of section containers, without a form, once a page showing the call is confirmed, container read from "name"                                                         |
| dashboard                 | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add docker.overview\`, or + on it in the TUI, puts it there, re-run every 2m                                                     |
| input:detail              | bool, default false — full detailed view                                                                                                                                                                      |

## docker.volume.list

Every volume of the daemon: its size, the containers that use it, its driver and when it was created. A stopped container still uses its volumes. One that none uses says `no container` and is graded warn, since it is what a tidy-up looks for; nothing here removes it.

The sizes are those of `docker system df -v`, for which the daemon adds up every file of every volume. That takes it seconds on a host with many, and when it does not answer in time, or refuses, the list comes by name without them and says so. It adds up its own local volumes and no other: one that a driver keeps elsewhere, or a local one mounted from NFS or CIFS, says `not measured`.

An anonymous volume is listed under the 64 characters docker named it, since docker takes no shorter form. **The labels and the driver options of a volume are not shown, nor asked for**: the options of one on NFS or CIFS hold its login.

| Field         | Value                                                                                                                                                                                                         |
|---------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id            | docker.volume.list                                                                                                                                                                                            |
| summary       | Volumes, the biggest first, with the containers that use them                                                                                                                                                 |
| safety        | read                                                                                                                                                                                                          |
| idempotent    | true                                                                                                                                                                                                          |
| cli           | rta docker volume list \[--host \<string>\] \[--context \<string>\]                                                                                                                                           |
| mcp-tool      | docker_volume_list                                                                                                                                                                                            |
| profiles      | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow docker --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:host    | string, group network, local (never offered to MCP callers), from config plugins.docker.host — daemon address, e.g. unix:///var/run/docker.sock — the CLI's own default when omitted                          |
| input:context | string, group network, local (never offered to MCP callers), from config plugins.docker.context — docker context to use — the current one when omitted, or \`default\` where a sandbox hides it               |
| set a key     | rta config set plugins.docker.host \<value>                                                                                                                                                                   |
| dashboard     | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add docker.volume.list\`, or + on it in the TUI, puts it there, re-run every 2m                                                  |
