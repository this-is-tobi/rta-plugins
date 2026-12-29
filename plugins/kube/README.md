# kube

Read-first Kubernetes: contexts, namespaces, pods and their logs, workloads and their restart

Asks for `kubeconfig` — granted, or not, with `rta plugin access add kube`.

Runs `kubectl`, looked up on $PATH: `rta doctor` says whether it is found.

## Capabilities

| Capability                    | Safety      | Summary                                                                                           |
|-------------------------------|-------------|---------------------------------------------------------------------------------------------------|
| kube.cert.list                | read        | Every TLS certificate this cluster stores as a Secret, and its expiry                             |
| kube.context.get              | read        | The current context in full: cluster, user and default namespace                                  |
| kube.context.list             | read        | Every context in this machine's kubeconfig, and which one is current                              |
| kube.context.set              | write       | Switch this machine's current kubeconfig context                                                  |
| kube.deployment.list          | read        | Deployments in one namespace or several, with how many replicas are actually ready                |
| kube.event.list               | read        | What the cluster is complaining about, oldest-running problems still visible                      |
| kube.log.get                  | write       | The last lines of one container's log, or of its run before the last restart                      |
| kube.metrics.node             | read        | Node CPU/memory usage against what the node can actually allocate                                 |
| kube.metrics.pod              | read        | Pod CPU/memory usage against each pod's own limit, worst pressure first                           |
| kube.metrics.pressure         | read        | Kernel pressure stall per node: is anything waiting, and is it getting worse                      |
| kube.namespace.list           | read        | Namespaces in the cluster, with their status and age                                              |
| kube.node.list                | read        | Nodes, with readiness, cordon state and the pressures a kubelet reports                           |
| kube.overview                 | read        | One cluster at a glance: its verdict, and what is not healthy                                     |
| kube.pod.list                 | read        | Pods in one namespace or several, with readiness, restarts and age                                |
| kube.pvc.list                 | read        | PersistentVolumeClaims: capacity, requested size, storage class and phase                         |
| kube.pvc.usage                | read        | How full each PersistentVolumeClaim actually is, worst first                                      |
| kube.quota.list               | read        | ResourceQuota pressure per namespace: used against hard, as a percentage                          |
| kube.rollout.restart          | write       | Replace the pods of one Deployment, StatefulSet or DaemonSet by its own rolling update            |
| kube.serviceaccount.list      | read        | ServiceAccounts this plugin has provisioned, and whether they look expired                        |
| kube.serviceaccount.provision | write       | Mint a scoped ServiceAccount, Role and token for an agent to use                                  |
| kube.serviceaccount.revoke    | destructive | Delete a provisioned ServiceAccount, Role and RoleBinding                                         |
| kube.workload.list            | read        | Deployments, StatefulSets, DaemonSets, Jobs and CronJobs, and whether each runs as it is meant to |

## Configuration

Under `plugins: kube@<digest>:` in rta's configuration, or in a profile's `set:`. An installed plugin's section is pinned to the artifact it is for, and `rta doctor` prints the exact line. The caller always wins, so a configured value is a default, never a lock. A profile can state a lock where it matters: its `only:` list fences an input to the values that connection reaches, and a call outside it is refused.

| Key                          | Read By                                                                                                                                                                                                                                                                                                                                                                                             | Help                                                                           |
|------------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|--------------------------------------------------------------------------------|
| context                      | kube.cert.list, kube.context.get, kube.deployment.list, kube.event.list, kube.log.get, kube.metrics.node, kube.metrics.pod, kube.metrics.pressure, kube.namespace.list, kube.node.list, kube.overview, kube.pod.list, kube.pvc.list, kube.pvc.usage, kube.quota.list, kube.rollout.restart, kube.serviceaccount.list, kube.serviceaccount.provision, kube.serviceaccount.revoke, kube.workload.list | kubeconfig context to use — the current one when omitted                       |
| log.get.lines                | kube.log.get                                                                                                                                                                                                                                                                                                                                                                                        | how many lines from the end                                                    |
| namespace                    | kube.cert.list, kube.deployment.list, kube.event.list, kube.metrics.pod, kube.pod.list, kube.pvc.list, kube.quota.list, kube.serviceaccount.list, kube.workload.list                                                                                                                                                                                                                                | namespaces to read, one call each, at most 30 — the context's own when omitted |
| namespace                    | kube.log.get                                                                                                                                                                                                                                                                                                                                                                                        | namespace the pod is in                                                        |
| namespace                    | kube.namespace.list, kube.pvc.usage                                                                                                                                                                                                                                                                                                                                                                 | only the rows of these namespaces — every namespace when omitted               |
| namespace                    | kube.overview                                                                                                                                                                                                                                                                                                                                                                                       | namespaces to read, one call each, at most 30 — every namespace when omitted   |
| namespace                    | kube.rollout.restart                                                                                                                                                                                                                                                                                                                                                                                | namespace the workload is in                                                   |
| namespace                    | kube.serviceaccount.provision                                                                                                                                                                                                                                                                                                                                                                       | namespace to provision the identity in                                         |
| namespace                    | kube.serviceaccount.revoke                                                                                                                                                                                                                                                                                                                                                                          | namespace it was provisioned in                                                |
| serviceaccount.provision.ttl | kube.serviceaccount.provision                                                                                                                                                                                                                                                                                                                                                                       | how long the minted token should last, such as 15m, 1h30m or 2d                |

## kube.cert.list

Reads type: kubernetes.io/tls Secrets only, selected server-side so no other secret's data ever leaves the API server for this process. The TLS Secrets it does select arrive whole, tls.key included — Kubernetes cannot project a subset of a Secret's data, so no way of asking avoids that. Only tls.crt is decoded; the private key is never parsed, rendered, logged or stored, but it does cross the wire into this process, and each read is a Secret list in the API server's audit log. So the certificates are read at most every 15 minutes per context and namespace, and kube.overview draws on the same read: an answer can be that old, and says so when it is. As a tile it is re-run at most hourly. The leaf certificate is judged: one a person renews warns within 30 days of its expiry, the window `cert.expiry` and `audit.web` use. One a controller renews warns once its renewal is overdue: with an eighth of its life left, three weeks at most, for cert-manager (`cert-manager.io/certificate-name` on the Secret), which renews with a third left unless its Certificate says later, and with 6 days left for a Secret a CloudNativePG Cluster owns, which it renews with 7 left. `renewed by` says which.

`namespace` is a list, each one read with a call of its own (at most 30) and merged into one table; naming none reads the context's own namespace. Under a profile that fences `namespace` a call must name its namespaces, and `all-namespaces` is refused.

| Field                | Value                                                                                                                                                                                                             |
|----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | kube.cert.list                                                                                                                                                                                                    |
| summary              | Every TLS certificate this cluster stores as a Secret, and its expiry                                                                                                                                             |
| safety               | read                                                                                                                                                                                                              |
| idempotent           | true                                                                                                                                                                                                              |
| cli                  | rta kube cert list \[--namespace \<value>...\] \[--all-namespaces\] \[--context \<string>\]                                                                                                                       |
| mcp-tool             | kube_cert_list                                                                                                                                                                                                    |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches       |
| example              | rta kube cert list --all-namespaces   # every certificate the cluster stores                                                                                                                                      |
| input:namespace      | stringSlice, completes, from config plugins.kube.namespace, the scope — a call names it, and a profile's \`set:\` never fills it — namespaces to read, one call each, at most 30 — the context's own when omitted |
| input:all-namespaces | bool, widens --namespace (refused while a profile fences it) — every namespace instead of the ones named                                                                                                          |
| input:context        | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                               |
| set a key            | rta config set plugins.kube.namespace \<value>                                                                                                                                                                    |
| dashboard            | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.cert.list\`, or + on it in the TUI, puts it there, re-run every 1h                                                          |

## kube.context.get

What a call from this machine would reach right now. Reads the kubeconfig only; the cluster is not contacted.

| Field         | Value                                                                                                                                                                                                       |
|---------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id            | kube.context.get                                                                                                                                                                                            |
| summary       | The current context in full: cluster, user and default namespace                                                                                                                                            |
| safety        | read                                                                                                                                                                                                        |
| idempotent    | true                                                                                                                                                                                                        |
| cli           | rta kube context get \[--context \<string>\]                                                                                                                                                                |
| mcp-tool      | kube_context_get                                                                                                                                                                                            |
| profiles      | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:context | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                         |
| set a key     | rta config set plugins.kube.context \<value>                                                                                                                                                                |
| dashboard     | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.context.get\`, or + on it in the TUI, puts it there, re-run every 30s                                                 |

## kube.context.list

Reads the kubeconfig only — no cluster is contacted, so this answers even when every cluster in it is unreachable. The current context is marked, and it is the one every other capability here uses unless config names another.

| Field                | Value                                                                                                                                                       |
|----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | kube.context.list                                                                                                                                           |
| summary              | Every context in this machine's kubeconfig, and which one is current                                                                                        |
| safety               | read                                                                                                                                                        |
| idempotent           | true                                                                                                                                                        |
| cli                  | rta kube context list                                                                                                                                       |
| mcp-tool             | kube_context_list                                                                                                                                           |
| grant required (mcp) | yes — a person must run \`rta grant allow kube.context.list\`                                                                                               |
| action:u             | switch to → kube.context.set, from the row, once a line saying what it does is confirmed, name read from "context"                                          |
| dashboard            | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.context.list\`, or + on it in the TUI, puts it there, re-run every 5s |

## kube.context.set

Rewrites current-context in the kubeconfig, which is what `kubectl config use-context` does. Every later command on this machine follows it — kubectl's, this plugin's, and anything else reading the same file — which is why it needs a grant naming the context you mean, and why the grant is worth reading twice before you issue it.

| Field                | Value                                                                                                                                |
|----------------------|--------------------------------------------------------------------------------------------------------------------------------------|
| id                   | kube.context.set                                                                                                                     |
| summary              | Switch this machine's current kubeconfig context                                                                                     |
| safety               | write                                                                                                                                |
| idempotent           | true                                                                                                                                 |
| cli                  | rta kube context set \<name>                                                                                                         |
| mcp-tool             | kube_context_set                                                                                                                     |
| grant required (mcp) | yes — a person must run \`rta grant allow kube.context.set\`, optionally naming one name                                             |
| example              | rta kube context set staging   # switch to another cluster's context                                                                 |
| input:name           | string, required, completes — the context to switch to — \`kube.context.list\` shows them, but needs a grant of its own for an agent |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                         |
| flash                | answers with a confirmation the launching view shows on its footer                                                                   |

## kube.deployment.list

Ready against desired, which is the number that says whether a rollout finished. `namespace` is a list, each one read with a call of its own (at most 30) and merged into one table; naming none reads the context's own namespace. Under a profile that fences `namespace` a call must name its namespaces, and `all-namespaces` is refused.

| Field                | Value                                                                                                                                                                                                             |
|----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | kube.deployment.list                                                                                                                                                                                              |
| summary              | Deployments in one namespace or several, with how many replicas are actually ready                                                                                                                                |
| safety               | read                                                                                                                                                                                                              |
| idempotent           | true                                                                                                                                                                                                              |
| cli                  | rta kube deployment list \[--namespace \<value>...\] \[--all-namespaces\] \[--context \<string>\]                                                                                                                 |
| mcp-tool             | kube_deployment_list                                                                                                                                                                                              |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches       |
| example              | rta kube deployment list --namespace production   # one namespace's deployments                                                                                                                                   |
| input:namespace      | stringSlice, completes, from config plugins.kube.namespace, the scope — a call names it, and a profile's \`set:\` never fills it — namespaces to read, one call each, at most 30 — the context's own when omitted |
| input:all-namespaces | bool, widens --namespace (refused while a profile fences it) — every namespace instead of the ones named                                                                                                          |
| input:context        | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                               |
| set a key            | rta config set plugins.kube.namespace \<value>                                                                                                                                                                    |
| action:R             | restart → kube.rollout.restart, from the row, once a line saying what it does is confirmed, name read from "deployment", namespace read from "namespace"                                                          |
| dashboard            | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.deployment.list\`, or + on it in the TUI, puts it there, re-run every 30s                                                   |

## kube.event.list

Warnings only unless `normal`: on a cluster running any active operator the Normal events are routine narration and outnumber the warnings heavily.

An Event is a counter, not a log line — a recurring problem updates the existing event rather than appending one — so first-seen and count are reported alongside last-seen. Those two columns are the payload: an event first seen eleven days ago with thirteen thousand occurrences is a different signal from a one-off thirty seconds ago, and last-seen alone renders them the same. It also means the usual "events only go back an hour" is true only for problems that stopped: the TTL runs from last-seen, so anything still recurring is never collected and its first-seen can be weeks old.

When a probe or a lifecycle hook runs a command, its event says what the command printed. That can hold a password, so an agent is given the event without it, and told so.

`namespace` is a list, each one read with a call of its own (at most 30) and merged into one table; naming none reads the context's own namespace. Under a profile that fences `namespace` a call must name its namespaces, and `all-namespaces` is refused.

| Field                | Value                                                                                                                                                                                                             |
|----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | kube.event.list                                                                                                                                                                                                   |
| summary              | What the cluster is complaining about, oldest-running problems still visible                                                                                                                                      |
| safety               | read                                                                                                                                                                                                              |
| idempotent           | true                                                                                                                                                                                                              |
| cli                  | rta kube event list \[--namespace \<value>...\] \[--all-namespaces\] \[--normal\] \[--context \<string>\]                                                                                                         |
| mcp-tool             | kube_event_list                                                                                                                                                                                                   |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches       |
| example              | rta kube event list --all-namespaces   # what is wrong anywhere in the cluster                                                                                                                                    |
| input:namespace      | stringSlice, completes, from config plugins.kube.namespace, the scope — a call names it, and a profile's \`set:\` never fills it — namespaces to read, one call each, at most 30 — the context's own when omitted |
| input:all-namespaces | bool, widens --namespace (refused while a profile fences it) — every namespace instead of the ones named                                                                                                          |
| input:normal         | bool — include Normal events, not only Warnings                                                                                                                                                                   |
| input:context        | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                               |
| set a key            | rta config set plugins.kube.namespace \<value>                                                                                                                                                                    |
| dashboard            | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.event.list\`, or + on it in the TUI, puts it there, re-run every 30s                                                        |

## kube.log.get

The end of what one container of one pod printed: its last `lines` lines, and no line older than `since` when that is given. `previous` reads the run before the last restart, which is where a container that keeps crashing said why.

Without `container` it is the one the pod names as its default (`kubectl.kubernetes.io/default-container`), or else its first, and the answer of a pod that has several says which was read and names the others. An init container and an ephemeral one are read by their name. The log is read once and never followed, and the last 4.0 MiB is held of one. The kubelet serves only the newest file of a log it has rotated, so just after a rotation there may be fewer lines than were asked for, or none.

**Behind a grant naming the namespace, for what it discloses**: a log holds whatever the program printed. It names the namespace and not the pod, whose name changes at every rollout.

| Field                | Value                                                                                                                                                                                                       |
|----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | kube.log.get                                                                                                                                                                                                |
| summary              | The last lines of one container's log, or of its run before the last restart                                                                                                                                |
| safety               | write                                                                                                                                                                                                       |
| idempotent           | true                                                                                                                                                                                                        |
| cli                  | rta kube log get \<pod> \[--namespace \<string>\] \[--container \<string>\] \[--previous\] \[--since \<duration>\] \[--lines \<int>\] \[--context \<string>\]                                               |
| mcp-tool             | kube_log_get                                                                                                                                                                                                |
| grant required (mcp) | yes — a person must run \`rta grant allow kube.log.get\`, optionally naming one namespace                                                                                                                   |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example              | rta kube log get web-7c9f6d5b8-x2x4p --namespace production   # the end of a pod's log                                                                                                                      |
| example              | rta kube log get web-7c9f6d5b8-x2x4p --namespace production --container web --previous   # what a container said before it crashed                                                                          |
| example              | rta kube log get web-7c9f6d5b8-x2x4p --namespace production --since 15m --lines 1000   # the last quarter of an hour                                                                                        |
| input:pod            | string, required, completes — the pod whose log to read                                                                                                                                                     |
| input:namespace      | string, required, completes, from config plugins.kube.namespace, the scope — a call names it, and a profile's \`set:\` never fills it — namespace the pod is in                                             |
| input:container      | string — which of the pod's containers — its default one, or else its first, when omitted                                                                                                                   |
| input:previous       | bool — the run before the container's last restart                                                                                                                                                          |
| input:since          | duration, a value of at least 1s — only what was printed in the last while, such as 10m or 2h                                                                                                               |
| input:lines          | int, default 100, a value from 1 to 5000, from config plugins.kube.log.get.lines — how many lines from the end                                                                                              |
| input:context        | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                         |
| set a key            | rta config set plugins.kube.namespace \<value>                                                                                                                                                              |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                |

## kube.metrics.node

Same metrics-server dependency as kube.metrics.pod. Allocatable, not capacity: a node reserves some of its own resources for the kubelet and system daemons, and allocatable is what workloads can actually be scheduled into.

| Field         | Value                                                                                                                                                                                                       |
|---------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id            | kube.metrics.node                                                                                                                                                                                           |
| summary       | Node CPU/memory usage against what the node can actually allocate                                                                                                                                           |
| safety        | read                                                                                                                                                                                                        |
| idempotent    | true                                                                                                                                                                                                        |
| cli           | rta kube metrics node \[--context \<string>\]                                                                                                                                                               |
| mcp-tool      | kube_metrics_node                                                                                                                                                                                           |
| profiles      | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:context | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                         |
| set a key     | rta config set plugins.kube.context \<value>                                                                                                                                                                |
| dashboard     | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.metrics.node\`, or + on it in the TUI, puts it there, re-run every 30s                                                |

## kube.metrics.pod

Needs the metrics-server add-on (metrics.k8s.io); a cluster without it names that in the error rather than a bare "not found". Sorted by memory pressure — the failure mode a container hits is OOMKilled, not "CPU too high" — so the pod closest to its own limit leads regardless of namespace or name. A pod's percentage is that of its container closest to its limit. Two calls for each namespace: the usage and the pods whose limits it is read against. `namespace` is a list, each one read with a call of its own (at most 30) and merged into one table; naming none reads the context's own namespace. Under a profile that fences `namespace` a call must name its namespaces, and `all-namespaces` is refused.

| Field                | Value                                                                                                                                                                                                             |
|----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | kube.metrics.pod                                                                                                                                                                                                  |
| summary              | Pod CPU/memory usage against each pod's own limit, worst pressure first                                                                                                                                           |
| safety               | read                                                                                                                                                                                                              |
| idempotent           | true                                                                                                                                                                                                              |
| cli                  | rta kube metrics pod \[--namespace \<value>...\] \[--all-namespaces\] \[--context \<string>\]                                                                                                                     |
| mcp-tool             | kube_metrics_pod                                                                                                                                                                                                  |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches       |
| example              | rta kube metrics pod --all-namespaces   # the pods under most pressure, cluster-wide                                                                                                                              |
| input:namespace      | stringSlice, completes, from config plugins.kube.namespace, the scope — a call names it, and a profile's \`set:\` never fills it — namespaces to read, one call each, at most 30 — the context's own when omitted |
| input:all-namespaces | bool, widens --namespace (refused while a profile fences it) — every namespace instead of the ones named                                                                                                          |
| input:context        | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                               |
| set a key            | rta config set plugins.kube.namespace \<value>                                                                                                                                                                    |
| dashboard            | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.metrics.pod\`, or + on it in the TUI, puts it there, re-run every 30s                                                       |

## kube.metrics.pressure

Reads the kubelet's own Summary API, not metrics-server. Pressure answers a question a usage percentage cannot: whether work is actually being held up. A node at 90% CPU with nothing waiting is a node being used well.

Each resource is reported over a 10-second and a 5-minute window, and the pair is the point — a short window above the long one is pressure building, below it is pressure clearing. That is the shape you would otherwise open a dashboard for.

The "some" series is reported, meaning at least one task was stalled. The "full" series is not: for CPU it is defined as zero at system level, so a node stalling a third of the time reads as perfectly idle through it.

Needs cgroup v2 and a Linux kernel 4.20 or newer; nodes without it are named rather than shown as zeroes. Needs the nodes/proxy permission — see kube.pvc.usage.

| Field         | Value                                                                                                                                                                                                       |
|---------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id            | kube.metrics.pressure                                                                                                                                                                                       |
| summary       | Kernel pressure stall per node: is anything waiting, and is it getting worse                                                                                                                                |
| safety        | read                                                                                                                                                                                                        |
| idempotent    | true                                                                                                                                                                                                        |
| cli           | rta kube metrics pressure \[--node \<string>\] \[--context \<string>\]                                                                                                                                      |
| mcp-tool      | kube_metrics_pressure                                                                                                                                                                                       |
| profiles      | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example       | rta kube metrics pressure --node worker-1   # the pressure on one node                                                                                                                                      |
| input:node    | string — one node instead of every node                                                                                                                                                                     |
| input:context | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                         |
| set a key     | rta config set plugins.kube.context \<value>                                                                                                                                                                |
| dashboard     | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.metrics.pressure\`, or + on it in the TUI, puts it there, re-run every 30s                                            |

## kube.namespace.list

The first capability here that contacts the cluster, so it is also the quickest way to find out whether the current context can reach one. `namespace` is a list that keeps only the rows of those namespaces; none shows every namespace, or the ones a profile fences `namespace` to. The cluster is read whole and the rest dropped before anything is shown.

| Field           | Value                                                                                                                                                                                                       |
|-----------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id              | kube.namespace.list                                                                                                                                                                                         |
| summary         | Namespaces in the cluster, with their status and age                                                                                                                                                        |
| safety          | read                                                                                                                                                                                                        |
| idempotent      | true                                                                                                                                                                                                        |
| cli             | rta kube namespace list \[--namespace \<value>...\] \[--context \<string>\]                                                                                                                                 |
| mcp-tool        | kube_namespace_list                                                                                                                                                                                         |
| profiles        | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:namespace | stringSlice, completes, from config plugins.kube.namespace — only the rows of these namespaces — every namespace when omitted                                                                               |
| input:context   | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                         |
| set a key       | rta config set plugins.kube.namespace \<value>                                                                                                                                                              |
| dashboard       | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.namespace.list\`, or + on it in the TUI, puts it there, re-run every 30s                                              |

## kube.node.list

Conditions, not usage — no metrics-server needed, unlike kube.metrics.node. Three statuses and they mean different things: NotReady is a kubelet reporting a problem, Unknown is a kubelet that stopped reporting at all, and SchedulingDisabled is an operator having cordoned the node on purpose. `since` is how long ago the readiness last changed. The pressure column is the kubelet's own MemoryPressure/DiskPressure/PIDPressure — a node can be Ready and under pressure at the same time, which is the state worth catching before it evicts anything.

| Field         | Value                                                                                                                                                                                                       |
|---------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id            | kube.node.list                                                                                                                                                                                              |
| summary       | Nodes, with readiness, cordon state and the pressures a kubelet reports                                                                                                                                     |
| safety        | read                                                                                                                                                                                                        |
| idempotent    | true                                                                                                                                                                                                        |
| cli           | rta kube node list \[--context \<string>\]                                                                                                                                                                  |
| mcp-tool      | kube_node_list                                                                                                                                                                                              |
| profiles      | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:context | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                         |
| set a key     | rta config set plugins.kube.context \<value>                                                                                                                                                                |
| dashboard     | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.node.list\`, or + on it in the TUI, puts it there, re-run every 30s                                                   |

## kube.overview

The first row, `status`, is the verdict: ok, or warn or fail with the worst facts. Fail is an uncordoned node not Ready, a pod not serving, a deployment with no replica ready, an expired certificate, or nothing readable (no kubectl or context is an error); warn is any other trouble a row names, or a row not read, but for nodes or Secrets a credential is refused. Then: the nodes (not Ready, under pressure or cordoned, `skew` when the kubelets span minor versions), the pods not serving by the reason they give, those left in Failed with how long ago, serving pods restarted over 10 times, deployments short of replicas or stuck, TLS certificates expired, expiring within 30 days or that a controller is late to renew, quotas over 80%, pod-slot headroom from the schedulable nodes' max-pods, and the context with the kubelet versions. A finished Job, a cordoned node, a rollout under way and a pod's first 15 minutes are said, and no fault. `detail` adds the server, the namespaces, the nodes, pods and deployments themselves, why each pod is down, and the ten last warning events.

Reads every pod, Deployment, ResourceQuota and TLS Secret of each namespace `namespace` lists (none: every namespace; at most 30), and for `detail` its warning events, with a call of its own for each, so a Role per namespace is enough. Give a list in a tile's `with:`, the call or a profile fence, not in `plugins.kube.namespace`, which provision and revoke read as text. The nodes are always the cluster's; with namespaces named the pod slots are not counted, a namespace a list could not be read in is named on that row, and a missing one is a warning. The TLS Secrets arrive whole, private keys included (see kube.cert.list), so they are read at most every 15 minutes per context and namespace, shared with it. A credential that cannot list the nodes, or the namespaces when some are named, still gets the rest.

| Field                | Value                                                                                                                                                                                                       |
|----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | kube.overview                                                                                                                                                                                               |
| summary              | One cluster at a glance: its verdict, and what is not healthy                                                                                                                                               |
| safety               | read                                                                                                                                                                                                        |
| idempotent           | true                                                                                                                                                                                                        |
| cli                  | rta kube overview \[--namespace \<value>...\] \[--all-namespaces\] \[--context \<string>\] \[--detail\]                                                                                                     |
| mcp-tool             | kube_overview                                                                                                                                                                                               |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:namespace      | stringSlice, completes, from config plugins.kube.namespace — namespaces to read, one call each, at most 30 — every namespace when omitted                                                                   |
| input:all-namespaces | bool, widens --namespace (refused while a profile fences it) — every namespace, which is also what naming none reads                                                                                        |
| input:context        | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                         |
| set a key            | rta config set plugins.kube.namespace \<value>                                                                                                                                                              |
| dashboard            | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.overview\`, or + on it in the TUI, puts it there, re-run every 1m                                                     |
| input:detail         | bool, default false — full detailed view                                                                                                                                                                    |

## kube.pod.list

`namespace` is a list, each one read with a call of its own (at most 30) and merged into one table; naming none reads the context's own namespace. Under a profile that fences `namespace` a call must name its namespaces, and `all-namespaces` is refused. Status, ready and restarts are what `kubectl get pods` prints for the same pod: the status is the word that explains the phase (Evicted, Terminating, Init:1/3, CrashLoopBackOff), and ready counts the containers that are ready over the containers the pod's spec declares, so a pod nothing has started yet reads 0/2 rather than 0/0. Restarts are worth reading: a pod that is Running and has restarted forty times is not healthy, and only one of those two facts shows in its status. `unhealthy` narrows to pods that are not serving: Failed, Pending, Unknown, stuck terminating past the time they were to be gone, or Running without every container ready. A pod in Succeeded is not included — a finished Job is not a broken one. Every pod that is not serving is kept, where kube.overview says which are a fault: one that is starting is not for its first 15 minutes, and one left in Failed is a warning there.

| Field                | Value                                                                                                                                                                                                             |
|----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | kube.pod.list                                                                                                                                                                                                     |
| summary              | Pods in one namespace or several, with readiness, restarts and age                                                                                                                                                |
| safety               | read                                                                                                                                                                                                              |
| idempotent           | true                                                                                                                                                                                                              |
| cli                  | rta kube pod list \[--namespace \<value>...\] \[--all-namespaces\] \[--unhealthy\] \[--context \<string>\]                                                                                                        |
| mcp-tool             | kube_pod_list                                                                                                                                                                                                     |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches       |
| example              | rta kube pod list --all-namespaces --unhealthy   # unhealthy pods across the cluster                                                                                                                              |
| example              | rta kube pod list --namespace production   # the pods of one namespace                                                                                                                                            |
| example              | rta kube pod list --namespace shop-web --namespace shop-billing   # the pods of two namespaces                                                                                                                    |
| input:namespace      | stringSlice, completes, from config plugins.kube.namespace, the scope — a call names it, and a profile's \`set:\` never fills it — namespaces to read, one call each, at most 30 — the context's own when omitted |
| input:all-namespaces | bool, widens --namespace (refused while a profile fences it) — every namespace instead of the ones named                                                                                                          |
| input:unhealthy      | bool — only pods that are not serving — Failed, Pending, Unknown, stuck terminating, or Running without every container ready                                                                                     |
| input:context        | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                               |
| set a key            | rta config set plugins.kube.namespace \<value>                                                                                                                                                                    |
| action:L             | log → kube.log.get, from the row, without a form, namespace read from "namespace", pod read from "pod"                                                                                                            |
| dashboard            | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.pod.list\`, or + on it in the TUI, puts it there, re-run every 30s                                                          |

## kube.pvc.list

Provisioned capacity, not how full a volume actually is — that number lives in kubelet volume stats, a different and more involved mechanism this does not reach. A Pending PVC (no bound PersistentVolume yet) reports its requested size and an empty capacity, which is the honest state of an unfulfilled claim. `namespace` is a list, each one read with a call of its own (at most 30) and merged into one table; naming none reads the context's own namespace. Under a profile that fences `namespace` a call must name its namespaces, and `all-namespaces` is refused.

| Field                | Value                                                                                                                                                                                                             |
|----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | kube.pvc.list                                                                                                                                                                                                     |
| summary              | PersistentVolumeClaims: capacity, requested size, storage class and phase                                                                                                                                         |
| safety               | read                                                                                                                                                                                                              |
| idempotent           | true                                                                                                                                                                                                              |
| cli                  | rta kube pvc list \[--namespace \<value>...\] \[--all-namespaces\] \[--context \<string>\]                                                                                                                        |
| mcp-tool             | kube_pvc_list                                                                                                                                                                                                     |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches       |
| example              | rta kube pvc list --namespace production   # the claims of one namespace                                                                                                                                          |
| input:namespace      | stringSlice, completes, from config plugins.kube.namespace, the scope — a call names it, and a profile's \`set:\` never fills it — namespaces to read, one call each, at most 30 — the context's own when omitted |
| input:all-namespaces | bool, widens --namespace (refused while a profile fences it) — every namespace instead of the ones named                                                                                                          |
| input:context        | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                               |
| set a key            | rta config set plugins.kube.namespace \<value>                                                                                                                                                                    |
| dashboard            | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.pvc.list\`, or + on it in the TUI, puts it there, re-run every 30s                                                          |

## kube.pvc.usage

The number kube.pvc.list deliberately does not report, because it comes from somewhere else entirely: the kubelet's Summary API, one call per node, rather than the PVC objects themselves.

Two limits worth knowing. Only volumes a live pod currently mounts are measured at all — an unmounted claim has no kubelet reporting on it and simply will not appear. And reaching this needs the nodes/proxy permission, which is indivisible: it covers the whole kubelet API including exec on every pod on the node. That is why this is a separate capability rather than columns on kube.pvc.list, and why neither it nor kube.metrics.pressure can be granted to a minted ServiceAccount.

A node that cannot be read is named, because a missing node means missing claims.

`namespace` is a list that keeps only the rows of those namespaces; none shows every namespace, or the ones a profile fences `namespace` to. The cluster is read whole and the rest dropped before anything is shown.

| Field           | Value                                                                                                                                                                                                       |
|-----------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id              | kube.pvc.usage                                                                                                                                                                                              |
| summary         | How full each PersistentVolumeClaim actually is, worst first                                                                                                                                                |
| safety          | read                                                                                                                                                                                                        |
| idempotent      | true                                                                                                                                                                                                        |
| cli             | rta kube pvc usage \[--namespace \<value>...\] \[--node \<string>\] \[--context \<string>\]                                                                                                                 |
| mcp-tool        | kube_pvc_usage                                                                                                                                                                                              |
| profiles        | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example         | rta kube pvc usage --node worker-1   # the claims on one node                                                                                                                                               |
| input:namespace | stringSlice, completes, from config plugins.kube.namespace — only the rows of these namespaces — every namespace when omitted                                                                               |
| input:node      | string — one node instead of every node                                                                                                                                                                     |
| input:context   | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                         |
| set a key       | rta config set plugins.kube.namespace \<value>                                                                                                                                                              |
| dashboard       | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.pvc.usage\`, or + on it in the TUI, puts it there, re-run every 5m                                                    |

## kube.quota.list

One row per resource a quota tracks, not one row per quota object — cpu, memory and pod-count headroom read as a percentage rather than two numbers to do the division on by hand. LimitRange objects are noted by count rather than fully modeled; their shape does not table-ize alongside a used/hard resource map. Two calls for each namespace: its quotas and its limit ranges. `namespace` is a list, each one read with a call of its own (at most 30) and merged into one table; naming none reads the context's own namespace. Under a profile that fences `namespace` a call must name its namespaces, and `all-namespaces` is refused.

| Field                | Value                                                                                                                                                                                                             |
|----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | kube.quota.list                                                                                                                                                                                                   |
| summary              | ResourceQuota pressure per namespace: used against hard, as a percentage                                                                                                                                          |
| safety               | read                                                                                                                                                                                                              |
| idempotent           | true                                                                                                                                                                                                              |
| cli                  | rta kube quota list \[--namespace \<value>...\] \[--all-namespaces\] \[--context \<string>\]                                                                                                                      |
| mcp-tool             | kube_quota_list                                                                                                                                                                                                   |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches       |
| example              | rta kube quota list --all-namespaces   # quota pressure across the cluster                                                                                                                                        |
| input:namespace      | stringSlice, completes, from config plugins.kube.namespace, the scope — a call names it, and a profile's \`set:\` never fills it — namespaces to read, one call each, at most 30 — the context's own when omitted |
| input:all-namespaces | bool, widens --namespace (refused while a profile fences it) — every namespace instead of the ones named                                                                                                          |
| input:context        | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                               |
| set a key            | rta config set plugins.kube.namespace \<value>                                                                                                                                                                    |
| dashboard            | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.quota.list\`, or + on it in the TUI, puts it there, re-run every 30s                                                        |

## kube.rollout.restart

What `kubectl rollout restart` does: the workload is marked, and its controller replaces the pods as its own update strategy says to, from the template it already has. Nothing else about it changes, its image included. A Deployment whose strategy is Recreate stops every pod before a new one starts, and the dry run says so.

It answers when the rollout begins and does not wait for its end: the receipt names the call that shows how far it is. Refused where no pod would be replaced: a Deployment that is paused, a workload that updates a pod only once it is deleted (OnDelete), a StatefulSet whose partition covers every replica. A workload of 0 replicas is left as it is, and the answer says so.

An agent needs a grant naming the namespace: one workload's name often stands in a staging and a production namespace of the same cluster.

| Field                | Value                                                                                                                                                                                                       |
|----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | kube.rollout.restart                                                                                                                                                                                        |
| summary              | Replace the pods of one Deployment, StatefulSet or DaemonSet by its own rolling update                                                                                                                      |
| safety               | write                                                                                                                                                                                                       |
| idempotent           | false                                                                                                                                                                                                       |
| cli                  | rta kube rollout restart \<name> \[--namespace \<string>\] \[--kind \<string>\] \[--context \<string>\]                                                                                                     |
| mcp-tool             | kube_rollout_restart                                                                                                                                                                                        |
| grant required (mcp) | yes — a person must run \`rta grant allow kube.rollout.restart\`, optionally naming one namespace                                                                                                           |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| example              | rta kube rollout restart web --namespace production   # replace the pods of a deployment                                                                                                                    |
| example              | rta kube rollout restart queue --namespace production --kind statefulset   # replace those of a statefulset                                                                                                 |
| input:name           | string, required, completes — the workload whose pods to replace                                                                                                                                            |
| input:namespace      | string, required, completes, from config plugins.kube.namespace, the scope — a call names it, and a profile's \`set:\` never fills it — namespace the workload is in                                        |
| input:kind           | string, default deployment, one of: deployment\|statefulset\|daemonset — what the workload is                                                                                                               |
| input:context        | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                         |
| set a key            | rta config set plugins.kube.namespace \<value>                                                                                                                                                              |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                |
| flash                | answers with a confirmation the launching view shows on its footer                                                                                                                                          |

## kube.serviceaccount.list

Only ServiceAccounts carrying provision's own label — not every ServiceAccount in the namespace. A minted token cannot be queried directly (Kubernetes does not persist a TokenRequest token as an object), so "expired" here is computed from the `ttl` and issue time provision recorded as annotations at mint time — a best-effort estimate, not a live check against the API server. `namespace` is a list, each one read with a call of its own (at most 30) and merged into one table; naming none reads the context's own namespace. Under a profile that fences `namespace` a call must name its namespaces, and `all-namespaces` is refused.

| Field                | Value                                                                                                                                                                                                             |
|----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | kube.serviceaccount.list                                                                                                                                                                                          |
| summary              | ServiceAccounts this plugin has provisioned, and whether they look expired                                                                                                                                        |
| safety               | read                                                                                                                                                                                                              |
| idempotent           | true                                                                                                                                                                                                              |
| cli                  | rta kube serviceaccount list \[--namespace \<value>...\] \[--all-namespaces\] \[--context \<string>\]                                                                                                             |
| mcp-tool             | kube_serviceaccount_list                                                                                                                                                                                          |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches       |
| input:namespace      | stringSlice, completes, from config plugins.kube.namespace, the scope — a call names it, and a profile's \`set:\` never fills it — namespaces to read, one call each, at most 30 — the context's own when omitted |
| input:all-namespaces | bool, widens --namespace (refused while a profile fences it) — every namespace instead of the ones named                                                                                                          |
| input:context        | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                               |
| set a key            | rta config set plugins.kube.namespace \<value>                                                                                                                                                                    |
| action:x             | revoke → kube.serviceaccount.revoke, from the row, in-namespace read from "Namespace", name read from "Name"                                                                                                      |
| dashboard            | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.serviceaccount.list\`, or + on it in the TUI, puts it there, re-run every 30s                                               |

## kube.serviceaccount.provision

Creates a ServiceAccount, a Role built from exactly the grants named in `grant` (nothing broader — an unmapped name refuses the whole request rather than silently granting less than asked), a RoleBinding, and a token scoped to `ttl`. A grant is either a kube.* capability ID (what that capability reads) or a bare word naming a cluster permission for whatever client the minted identity is handed to: logs, workloads, services, and — the one write — rollout, which carries patch on workloads and is meant for environments where changing what runs is acceptable. Returns the assembled kubeconfig — to the terminal, or to `out`, which refuses an existing file unless `force` says to replace it. Refuses to run anywhere but a person's own CLI/TUI: an agent must never be able to mint its own parallel credential. There is no link enforced between `ttl` and any `grant.allow` TTL issued elsewhere — matching them is the operator's convention to keep, not something this checks.

| Field           | Value                                                                                                                                                                                                                                                                                                              |
|-----------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id              | kube.serviceaccount.provision                                                                                                                                                                                                                                                                                      |
| summary         | Mint a scoped ServiceAccount, Role and token for an agent to use                                                                                                                                                                                                                                                   |
| safety          | write                                                                                                                                                                                                                                                                                                              |
| idempotent      | false                                                                                                                                                                                                                                                                                                              |
| cli             | rta kube serviceaccount provision \<name> \[--namespace \<string>\] --grant \<value>... \[--ttl \<duration>\] \[--out \<path>\] \[--force\] \[--context \<string>\]                                                                                                                                                |
| mcp-tool        | none — for the person at the terminal, never an agent                                                                                                                                                                                                                                                              |
| profiles        | --profile \<name> runs this against a configured connection; \`only:\` in a profile's entry fences an input to the values it reaches                                                                                                                                                                               |
| example         | rta kube serviceaccount provision agent-ro --namespace production --grant kube.pod.list --grant kube.event.list --ttl 15m   # a read-only token for an agent, good for a quarter of an hour                                                                                                                        |
| input:name      | string, required — name for the new ServiceAccount, Role and RoleBinding (all three share it)                                                                                                                                                                                                                      |
| input:namespace | string, required, completes, from config plugins.kube.namespace — namespace to provision the identity in                                                                                                                                                                                                           |
| input:grant     | stringSlice, required, one of: kube.deployment.list\|kube.event.list\|kube.log.get\|kube.metrics.pod\|kube.pod.list\|kube.pvc.list\|kube.quota.list\|kube.workload.list\|logs\|rollout\|services\|workloads — what the identity may do: a kube.* capability ID, or logs, workloads, services, rollout — repeatable |
| input:ttl       | duration, required, a value from 10m to 49710d, from config plugins.kube.serviceaccount.provision.ttl — how long the minted token should last, such as 15m, 1h30m or 2d                                                                                                                                            |
| input:out       | path, local (never offered to MCP callers) — write the kubeconfig to this file (0600) instead of printing it                                                                                                                                                                                                       |
| input:force     | bool, local (never offered to MCP callers) — replace \`out\`'s file if it already exists                                                                                                                                                                                                                           |
| input:context   | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                                                                                                                                |
| set a key       | rta config set plugins.kube.namespace \<value>                                                                                                                                                                                                                                                                     |
| dashboard       | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                                                                                                                       |

## kube.serviceaccount.revoke

A TokenRequest bearer token has no independent early-revocation API — it stays valid until its own `ttl` runs out, regardless of anything rta does. Deleting the ServiceAccount is what invalidates every token minted against it immediately, and because provision never reuses one ServiceAccount across grants, this always means "this one identity", never "every agent's access at once". Refuses to touch anything not carrying provision's own label, so this cannot be used to delete an unrelated ServiceAccount that happens to share a name. Tolerates any of the three objects already being gone (a previous partial provision, or a previous revoke run twice) rather than refusing on the first missing piece.

| Field                | Value                                                                                                                                                                                                       |
|----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | kube.serviceaccount.revoke                                                                                                                                                                                  |
| summary              | Delete a provisioned ServiceAccount, Role and RoleBinding                                                                                                                                                   |
| safety               | destructive                                                                                                                                                                                                 |
| idempotent           | false                                                                                                                                                                                                       |
| cli                  | rta kube serviceaccount revoke \<name> \[--namespace \<string>\] \[--in-namespace \<string>\] \[--context \<string>\]                                                                                       |
| mcp-tool             | kube_serviceaccount_revoke                                                                                                                                                                                  |
| grant required (mcp) | yes — a person must run \`rta grant allow kube.serviceaccount.revoke\`, optionally naming one name                                                                                                          |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches |
| input:name           | string, required, completes — the ServiceAccount to revoke                                                                                                                                                  |
| input:namespace      | string, required, group target, completes, local (never offered to MCP callers), from config plugins.kube.namespace — namespace it was provisioned in                                                       |
| input:in-namespace   | string — act only if this is the namespace the call is for                                                                                                                                                  |
| input:context        | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                         |
| set a key            | rta config set plugins.kube.namespace \<value>                                                                                                                                                              |
| dashboard            | never a tile — a tile runs on a timer with no confirmation, and this mutates                                                                                                                                |

## kube.workload.list

Ready is ready pods over the pods wanted, for a Job its completions and for a CronJob its runs under way. The status is Down with no pod ready and Short with some missing; a Deployment whose controller gave up on a rollout says Rollout stuck, and a CronJob how its last run ended. The detail has the reason, how far a rollout is, how long a Job took and the schedule of a CronJob.

`unhealthy` keeps what is down, short, stuck or failed. A finished or suspended Job, a CronJob that is suspended or has not run yet, a workload scaled to 0 and a rollout under way are no fault. A StatefulSet and a DaemonSet never give up on a rollout, so one stuck on its first pod still says Rolling out, with how many are updated: the pod is in kube.pod.list.

One call for each kind and namespace, so a credential that may not read one kind gets the others, and is told which is missing. `namespace` is a list, each one read with a call of its own (at most 30) and merged into one table; naming none reads the context's own namespace. Under a profile that fences `namespace` a call must name its namespaces, and `all-namespaces` is refused.

| Field                | Value                                                                                                                                                                                                             |
|----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| id                   | kube.workload.list                                                                                                                                                                                                |
| summary              | Deployments, StatefulSets, DaemonSets, Jobs and CronJobs, and whether each runs as it is meant to                                                                                                                 |
| safety               | read                                                                                                                                                                                                              |
| idempotent           | true                                                                                                                                                                                                              |
| cli                  | rta kube workload list \[--namespace \<value>...\] \[--all-namespaces\] \[--kind \<value>...\] \[--unhealthy\] \[--context \<string>\]                                                                            |
| mcp-tool             | kube_workload_list                                                                                                                                                                                                |
| profiles             | --profile \<name> runs this against a configured connection; over MCP that always needs \`rta grant allow kube --profile \<name>\`; \`only:\` in a profile's entry fences an input to the values it reaches       |
| example              | rta kube workload list --all-namespaces --unhealthy   # what does not run anywhere in the cluster                                                                                                                 |
| example              | rta kube workload list --namespace production --kind cronjob --kind job   # the batch work of one namespace                                                                                                       |
| input:namespace      | stringSlice, completes, from config plugins.kube.namespace, the scope — a call names it, and a profile's \`set:\` never fills it — namespaces to read, one call each, at most 30 — the context's own when omitted |
| input:all-namespaces | bool, widens --namespace (refused while a profile fences it) — every namespace instead of the ones named                                                                                                          |
| input:kind           | stringSlice, one of: deployment\|statefulset\|daemonset\|cronjob\|job — only these kinds — every one when omitted                                                                                                 |
| input:unhealthy      | bool — only what does not run as it is meant to — down, short of pods, stuck in a rollout or failed                                                                                                               |
| input:context        | string, group network, completes, local (never offered to MCP callers), from config plugins.kube.context — kubeconfig context to use — the current one when omitted                                               |
| set a key            | rta config set plugins.kube.namespace \<value>                                                                                                                                                                    |
| action:R             | restart → kube.rollout.restart, from the row, once a line saying what it does is confirmed, kind read from "kind", name read from "name", namespace read from "namespace"                                         |
| dashboard            | not on the automatic dashboard — it declines to run unasked; \`rta dashboard add kube.workload.list\`, or + on it in the TUI, puts it there, re-run every 30s                                                     |
