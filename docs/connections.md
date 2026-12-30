# Connecting dcimsum to other systems

Where alerts go, the store that passwords can stay in, which clusters are asked about their nodes, the NetBox or
openDCIM the record comes from, and what BMC screens and switched PDU outlets need. How servers, BMCs and switches are
read is in [Reading your machines](collection.md), and people who sign in with an account they have in
[Sign-in](sign-in.md).

- [Alerts](#alerts)
- [Tickets](#tickets)
- [Secret stores](#secret-stores)
- [Clusters](#clusters)
- [Following a NetBox](#following-a-netbox)
- [Importing from openDCIM](#importing-from-opendcim)
- [The serial port behind a jump host](#the-serial-port-behind-a-jump-host)
- [Graphical consoles](#graphical-consoles)
- [Switching PDU outlets](#switching-pdu-outlets)
- [MCP clients](#mcp-clients)

## Alerts

An admin adds channels on the Alerts page, to the messengers and services [below](#where-it-sends), to mail or to a
webhook, and to a Jira or a ServiceNow that then has a [ticket](#tickets) for each issue. Operators read what each
channel tells of and what was sent, without its address. While a channel is set up, its sheet shows which issues of the
last seven days it would have told of, by how many messages, and how a message of it reads, and "Send test" tries it
before it is saved.

### What a channel tells of

| Line | What it takes |
|:--|:--|
| What | every kind of issue, only some, all but some, or only what other channels pass on; warnings and critical ones, or critical ones alone. The kinds are in [groups](#kinds-of-issue), and a group takes in the kinds that join it later. |
| Where | server room, [team](features.md#teams-and-places), rack, role, tag, type of device, name (`gpu*`) and each [custom field](features.md#custom-fields), each as "is" or "is not". All of them have to hold. Of the rack itself a name and a tag are the rack's. An issue of no device has no role and no type. A device with no value in a custom field has that of its rack. |
| When | always, or on some days of the week from one time to another, in the time zone of the installation; at other times nothing, or critical ones alone. What is held back is told when the time comes, if it is still wrong. |
| Once it lasts | as soon as it starts, or after so many minutes, for what comes and goes. |

Devices that fail together, as when a rack loses its power, come as one message, and a device that answers neither over
SSH nor by its BMC is one line of it.

A channel that told of every kind before an upgrade also tells of the new kinds that say that something is broken, such
as `bmc.log` or `dimm`, and of the two of [gateways](gateways.md). Other new kinds are left out of it, and "What" shows
them, to be taken in there: those that came with 0.6.0, and with 0.8.0 `snmp.battery_replace`, `snmp.self_test` and
`space.reservation_over`.

### How it tells

- **Repeat**: an issue that is still there is told again after so many hours, until someone acknowledges it. Warranties,
  due dates and old credentials are told once.
- **Escalate**: an issue that nobody has acknowledged after so many minutes goes on to another channel, whatever that
  channel's own conditions are. A channel can be set to get nothing but that.
- **Acknowledge** in a message opens the issues that it told of, with the question who knows of them. Opening it changes
  nothing, so a messenger that looks at links acknowledges nothing, and it takes a sign-in as an operator. Who did it
  can be told as well, and stops the repeats. The links begin with `--public-url`, or without one with the address at
  which dcimsum was open when a channel was last saved.
- **Heartbeat**: a sign that dcimsum works, every so many minutes or once a day at 09:00, for a service that raises an
  alarm when none comes. It comes in maintenance windows and outside of the channel's hours too.
- **Wording**: a title and a line of an issue of one's own, with parts such as `{device}`, `{what}`, `{value}` and
  `{url}` put in. Without them, the first line says what is wrong, where and how serious it is.

A message that a receiver does not take for now is sent again with growing gaps for a day, also after a restart of the
server; one that it refuses, as with 404, is given up. What a message that was given up told of counts as not told: the
channel is tried once an hour, and gets what is wrong then in one message. It gets it at once when the channel is
changed or a test arrives. A channel that does not work is under "Needs attention" on the dashboard, and an issue that
the other channels are told of.

### Maintenance windows

A maintenance window, `dcimsum quiet` on the command line, stops the alerts of devices, racks, rooms or everything while
someone works on them. It can come again every week. When it is over, what began in it and is still wrong is told, and
the end of what was told before it; what was told before and is as it was is not told again.

Maintenance windows, and the work orders that have a time and are not canceled, also show in a calendar program.
Everyone makes an address of their own, in the sheet that "Maintenance window" opens on the Issues page or with
`dcimsum quiet calendar --new`, and adds it to the program as a subscription. The address has a long random key in it
and opens the maintenance windows and those work orders and nothing else, without a sign-in; a work order shows there
with its title, notes and racks. It is shown once and kept as a hash. It ends when it is replaced or turned off, when
the password changes, and with the account. The program has to reach the server: a calendar service on the internet
reads nothing from a server inside a network. The address begins with `--public-url`, or without one with the address
that the page was opened at. The key is left out of dcimsum's own log; a proxy in front of it has a log of its own.

### Where it sends

| Channel | What it needs, and where that is | What arrives |
|:--|:--|:--|
| Slack | The address of an incoming webhook, from a Slack app. Rocket.Chat takes the same messages. | Attachments with a strip in red for critical, yellow for a warning and green for what is resolved |
| Teams | The address that the Workflows app gives for "Post to a channel when a webhook request is received" | An Adaptive Card of version 1.2 in the color of the worst of it |
| Discord | The address of a webhook, from the channel's settings under Integrations. `?thread_id=` in it posts to a thread. | Embeds with the same strips. Nobody is mentioned, whatever a device is called. |
| Google Chat | The address of a webhook, from the menu of the space under Apps & integrations | A card. What follows on an issue goes under the message that told of it, where the space has threads. |
| Mattermost | The address of an incoming webhook, under Integrations | Attachments with the same strips |
| Telegram | The token of a bot, which `@BotFather` makes, and the chat. A bot learns of a chat when somebody writes in it, and the form then has it to pick, and keeps its name; the number can be typed as well, with `/N` after it for a topic. | Text with a circle in the color |
| PagerDuty | The integration key of an Events API V2 integration of a service, and the service region | An alert for each issue: triggered, acknowledged and resolved under one key. A test is an alert that is resolved at once. |
| ntfy | The topic, the address of the server unless it is ntfy.sh, and an access token where the topic is protected | A notification with priority 5 for critical, 4 for a warning and 3 for what is resolved |
| Jira, ServiceNow | See [Tickets](#tickets) | A ticket for each issue |

A message that is longer than a service takes has as many lines as fit and says how many issues there are besides. A
service that asks to wait, with 429 and `Retry-After` or a time in its answer, is asked again no sooner, and after an
hour at the latest.

Two more:

- Mail: a mail server with STARTTLS or TLS; a password is never sent without one of them. A mail has the message as text
  and as HTML, and one about issues that were told of before answers that mail.
- Webhook: a POST with JSON, which has the issues as fields and as `title` and `text`. `event` is `issues`, `test`, or
  `alive` for a heartbeat. `opened` are new issues, `again` those told of before that are still there, `acked` those
  someone has acknowledged since, and `ended` those that are over; each has its `code`, `group`, `level`, `value`,
  `limit` and `url`.

Addresses on private networks are allowed. Loopback addresses, which are services on the server's own machine, are
refused unless it was started with `--allow-this-host`, since a service that listens there trusts whoever reaches
it. Link-local addresses, where clouds hand out credentials, are always refused, and redirects are not followed. A
proxy is taken from `HTTPS_PROXY`, and a private certificate authority from `SSL_CERT_FILE`.

Every request of a webhook carries an `Idempotency-Key`, which stays the same when a message is sent again because
nobody knows whether it arrived: a receiver that has seen the key has the message already. With a signing secret it
also carries `X-Dcimsum-Timestamp` and `X-Dcimsum-Signature`, which is `sha256=` and the HMAC-SHA256 of the timestamp, a
full stop and the body as it came:

```python
import hashlib, hmac

def is_from_dcimsum(secret: str, headers, body: bytes) -> bool:
    signed = headers["X-Dcimsum-Timestamp"].encode() + b"." + body
    want = "sha256=" + hmac.new(secret.encode(), signed, hashlib.sha256).hexdigest()
    return hmac.compare_digest(want, headers["X-Dcimsum-Signature"])
```

### From a terminal

```sh
dcimsum alerts list
dcimsum alerts show "Night shift" > night.json      # all that is set, without the address and the secret
dcimsum alerts try night.json                       # a test message, before anything is stored
dcimsum alerts save night.json --address-file url   # adds the channel, or changes the one of its name; a token is in --secret-file
dcimsum alerts preview "Night shift" --days 30      # what it would have told
dcimsum quiet add --rack A01 --rack A02 --from 02:00 --for 1h --weekly tue,thu --reason "reboots"
```

### What was run against what

ntfy 2.39 and Mattermost 12.2 were run and took each kind of message (`scripts/messengertest.sh`). Discord, Google Chat,
Telegram and PagerDuty were written after their makers' documentation alone, and the tests hold what is sent and what is
answered to that.

### Kinds of issue

| Group | Kinds |
|:--|:--|
| access | `ssh`, `bmc`, `snmp` (a device does not answer or refuses), `gateway.offline`, `gateway.elsewhere`, `bmc.other_machine`, `power_off`, `link`, `ib_port` |
| hardware | `drive`, `array`, `raid_controller`, `psu`, `gpu_lost`, `gpu_fault`, `gpu_ecc`, `gpu_link`, `pci_link`, `dimm`, `bmc.log`, `kernel.hardware`, `sensor`, `bmc_health` |
| power | `power.over` (a PDU, a UPS, a circuit, a panel or a source carries more than its rating), `power.failover_over`, `power.single_source`, `power.on_battery`, `power.battery_low`, `power.ups_load`, `snmp.bank_over` (a phase or a breaker of a PDU carries more than 80% of its rating, the setting `health.bank_warning_percent`, or more than the limit set on the PDU), `snmp.battery_replace` (a UPS says that its battery is to be replaced), `snmp.self_test` (the last self-test of a UPS failed), `rack.power_over` (a rack draws more than its budget), `cooling.alarm`, `leak.detected`, `snmp.smoke`, `inlet`, `gpu_temp` |
| capacity | `filesystem.hung` (its server does not answer), `filesystem`, `filesystem.filling` (full within the days of the setting `health.disk_full_days`, going on as over the last week), `memory`, `rack.weight_over`, `spare.low`, `space.reservation_over` (units of a rack are still reserved after the day they were reserved for) |
| software | `cluster_node`, `cluster_alert`, `tool.stuck`, `service`, `certificate`, `clock` |
| warranty | `life.warranty_ending`, `life.end_of_support`, `life.firmware` (a device has other firmware than the baseline of its model, where the baseline asks for issues), `life.rma_return` (an old part is to be sent back to its maker within three days), `check.overdue` |
| dcimsum | `backup.failed`, `server.disk` (the disk with the data folder is filling, or has no room for the next backup), `server.lost` (one of several servers is gone without a word), `alert.failed`, `cluster.unreachable`, `netbox.failed`, `secret_store.error`, `secret.old` (a credential older than the setting `health.secret_days`) |

A device that does not answer once is a warning, and critical when it does not answer twice in a row over SSH. A reading
is an issue from its limit on, and over only when it is some way back under it: by the settings
`health.recover_percent` and `health.recover_c`, 2 percentage points and 2 °C unless they are changed, an inlet of 32 °C
is an issue until it is at 30 °C. The limits are settings of the installation. A room or a device can have limits of its
own, on the Settings page, in the menu of the device, or with `dcimsum limits set --device db01
memory_warning_percent=99`; 0 turns one off.

## Tickets

A channel to a Jira or a ServiceNow opens a ticket for each issue, by the same conditions, hours, escalation and
maintenance windows as any other channel. What is asked for is who signs in; the projects, types, priorities, people,
groups and states are then picked from what the service has.

| | Jira Cloud | Jira Data Center | ServiceNow |
|:--|:--|:--|:--|
| Address | `https://NAME.atlassian.net` | that of the Jira, with its path | `https://NAME.service-now.com` |
| Signs in with | The email address of an account and an API token of it, from id.atlassian.com under Security | A personal access token, from the profile of an account | A user and its password, or an API key alone |
| The account needs | Browse projects, Create issues, Add comments and, where tickets are moved, Transition issues in the project | the same | To read and write the table, `incident` unless another is set, and to read `sys_choice`, `sys_user_group` and `sys_user` for the lists |
| A ticket has | Project, type, priority, assignee, labels | the same | Impact and urgency, from which the ServiceNow works out the priority, assignment group, assignee |

### One issue, one ticket

- An issue gets its ticket when it would be told, thirty seconds after it began or later. SSH and BMC of one device that
  do not answer are one ticket. Three devices or more of a rack that fail within minutes of each other are one, and
  three such racks of a room are one for the room.
- The ticket gets a comment when an issue of it gets worse, with the priority of critical ones, when somebody
  acknowledges one, and when one is over. Once all of them are over it is moved to the state that was picked, or stays
  where it is when none was.
- An issue counts as over for its ticket after ten minutes. One that is back before that is not mentioned. One that is
  back later, within a day or the time that is set, is a comment on the same ticket, which goes back to the state it
  had; after that time it is a new ticket.
- A device, a rack or a room that is deleted in dcimsum takes its issues with it, and their ticket is told so and moved
  as when they are over. A PagerDuty has its alert resolved. Where the service refuses that, or the channel is off, it
  is told later: once an hour for a week, or when the channel is on again.
- What ends while the channel is off is told once it is on again.
- A new channel begins with the issues that come after it. Those that are there can be taken in when it is made, and are
  otherwise opened when they turn critical. Twenty tickets at most are opened in one go, and more a few minutes later.
- A ticket whose opening was not answered is looked for a minute later, before it is tried again, by a mark that each
  has: a label `dcimsum-...` in a Jira, the correlation ID in a ServiceNow.
- A channel that goes to another server, or to another table of a ServiceNow, lets go of the tickets it opened. They
  stay as they are, and so does what dcimsum shows of them. The form asks whether what is still wrong has new ones
  opened there; `existing` says so in the API, and `--existing` on the command line.
- A ticket that somebody deletes is not opened again. One that somebody closes while the issue is still there stays
  closed.
- A ticket that takes nothing more, as one that was archived or moved to where dcimsum may not write, is tried again by
  itself every hour, and other tickets do not wait for it. The list of channels, the channel and its log say which it is
  and what the service answered. An issue that is back on such a ticket gets a new one. In the same way an event that a
  PagerDuty refuses holds up no other: it is in the log, and two messages that are refused one after the other are said
  of the channel. The end of something deleted is not counted among those.
- A Jira that no longer takes the token may say that a ticket is not there. It is asked once who it is signed in as
  then, and if it refuses that, the channel says that the sign-in was refused and no ticket is taken for deleted. The
  Jira Data Center 10.3 that this was tried on refused a revoked token outright, with 401. The description of Jira Cloud
  has 404 both for a ticket that is not there and for one that may not be seen.

A field that the project does not take, such as a priority that is on no screen, is left out, and the log of the channel
says so. Fields that a project asks for and dcimsum knows nothing of are given as JSON under More fields, as
`{"components": [{"name": "DC"}]}`.

### Where a ticket shows

An issue has the key of its ticket beside it, with a link: in the list of issues, on the page of its device and in its
history with its state, and on the dashboard by the key alone. The list of devices has a mark that leads there. The API
has them as `tickets`, and `dcimsum issues` and the answers of MCP say them too. A viewer sees them as well. The state
is read back with one request for up to a hundred tickets of a channel, five minutes apart at least: twelve requests an
hour. A service that does not answer is asked less and less, down to once an hour, and one that is over here and there
is not read after two days.

A work order can have a ticket too. "Open a ticket" in its menu makes one with its title, notes, time and steps, and a
ticket that is there is linked by typing its key, as `OPS-231`, or its address. An operator of everything may do both.
Somebody who is given some places alone sees the tickets of their issues with key, link and state, and neither the
channel nor the title of a ticket that is about other places as well.

```sh
dcimsum alerts choices jira.json --secret-file token   # the projects, types, states and people there are
dcimsum alerts try jira.json --secret-file token       # opens a test ticket, and closes it
dcimsum alerts save jira.json --secret-file token
dcimsum work ticket 12 "Hardware tickets"              # a ticket for a work order
dcimsum work set 12 --ticket OPS-231                   # or one that is there
```

with a file such as

```json
{
  "name": "Hardware tickets",
  "kind": "jira",
  "enabled": true,
  "tell_ended": true,
  "groups": ["hardware"],
  "server": "https://example.atlassian.net",
  "account": "dcimsum@example.com",
  "ticket": {
    "project": "OPS",
    "type": "Task",
    "priority_critical": "High",
    "labels": ["datacenter"],
    "over_state": "Done"
  }
}
```

A Jira Data Center 10.3 was run and had its tickets opened, commented on, moved, read back and looked for
(`scripts/jiratest.sh`). Jira Cloud and ServiceNow were not: what is asked of them was written after their makers'
descriptions alone, the OpenAPI description of version 3 of the Jira Cloud platform and the reference of the Table API,
and the tests play both by these.

## Secret stores

The passwords and keys that dcimsum signs in to devices with are sealed in its own database, or stay in a HashiCorp
Vault or an OpenBao. An admin adds the store under Access, Stores, or with `dcimsum stores add`, and a credential then
names a place in it: the path with its mount in front, as `vault kv get` takes it, and the field. Both versions of the
KV engine are read. The token of a cluster or a NetBox, the password of an openDCIM and the secret of an identity
provider can be there too, and so can the address, token or password of an alert channel: their forms offer it once
there is a store, and the API and the command line take `store://Vault/secret/dc/kubernetes#token` in the place of the
secret.

- The secrets are read every minute. A password that is changed in the store is used here a minute later, and nothing
  of it is written into dcimsum's database, its backups or its log.
- While the store does not answer, what was read last is used for an hour, and nobody waits for it. After that the
  devices with these credentials are not collected from, which is an issue of the store and not of each device.
- The token has to be able to read the secrets and nothing more. One that can be renewed is renewed. With an AppRole
  dcimsum signs in anew whenever its token ends, so the secret id has to be good for any number of uses.
- The token is sealed like the other secrets and goes only to the address, certificate authority, namespace and way of
  signing in it was given for.

```sh
vault policy write dcimsum - <<'END'
path "secret/data/dc/*" { capabilities = ["read"] }
END
vault token create -policy=dcimsum -period=24h -orphan -field=token > token
dcimsum stores add Vault --address https://vault.example.com:8200 --secret-file token
```

What dcimsum reads was tried on HashiCorp Vault 1.21 and OpenBao 2.4 (`scripts/vaulttest.sh`).

Whichever place a credential has its secret in, its form can sign in to one device with what is typed, before it is
saved for all of them, and lists the devices, rules and access paths that use it. The list says when each secret was
last changed; one that was not changed for longer than the setting `health.secret_days`, a year without another, stands
out. On the command line that is `dcimsum credentials try`, `uses` and `replace`.

A device has the credential that a rule gives it, or one of its own, which goes before every rule: a search of a network
gives a new device the one that got in. An admin changes it on the device's page, or for many devices at once with
**Change** in their list, and `Rules` there has them follow the rules again. On the command line it is `dcimsum
credentials use NAME --device cn001,cn002`, and `--rules --for ssh` in place of the name.

## Clusters

A Kubernetes, a Slurm or a Prometheus says how its nodes are, and dcimsum puts that beside the devices that the nodes
are. An admin adds one on the Clusters page or with `dcimsum clusters add`. It is read every minute, and reading changes
nothing in it. A node is found to be a device by its name, its hostname or its address; the page lists those that are
none of them, for someone to say which device each is. A node that is down, and an alert that fires, is an issue of its
device and is told like any other; that can be turned off for each cluster. A node that someone cordoned or drained
shows as such and is no issue.

### A Kubernetes

The address is that of the API server, such as `https://203.0.113.10:6443`, with the certificate of its authority and
a token. The token needs to read nodes, and pods for their number on each node:

```yaml
# dcimsum-reader.yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: dcimsum-reader
  namespace: kube-system
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: dcimsum-reader
rules:
  - apiGroups: [""]
    resources: [nodes, pods]
    verbs: [get, list]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: dcimsum-reader
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: dcimsum-reader
subjects:
  - kind: ServiceAccount
    name: dcimsum-reader
    namespace: kube-system
---
# A token that lasts until this Secret is deleted.
apiVersion: v1
kind: Secret
type: kubernetes.io/service-account-token
metadata:
  name: dcimsum-reader
  namespace: kube-system
  annotations:
    kubernetes.io/service-account.name: dcimsum-reader
```

```sh
kubectl apply -f dcimsum-reader.yaml
kubectl config view --minify -o jsonpath='{.clusters[0].cluster.server}'
kubectl -n kube-system get secret dcimsum-reader -o jsonpath='{.data.ca\.crt}' | base64 -d > ca.crt
kubectl -n kube-system get secret dcimsum-reader -o jsonpath='{.data.token}' | base64 -d > token
dcimsum clusters add gpu --kind kubernetes --address https://203.0.113.10:6443 --ca-file ca.crt --secret-file token
```

### A Slurm

A Slurm is asked with `scontrol show nodes` on one of its machines, such as a login node, over SSH. The machine is a
device on record, and is reached with the credential and the jump hosts that collection uses for it. For reading, its
account needs no rights in Slurm, and what is run does not use sudo.

```sh
dcimsum clusters add hpc --kind slurm --device login01
```

### A Prometheus

The address is that of a Prometheus, or of an Alertmanager, which leaves out what is silenced there. An alert that
fires is put on the device that its label `instance` names, with or without a port; other labels, such as `node`, can be
given instead. Basic auth, a bearer token and the certificate of a private authority are optional. An alert with the
severity `critical`, `page`, `fatal` or the like is a critical issue, `info` and `none` are no issue, and the rest,
`error` among them, are warnings.

```sh
dcimsum clusters add alerts --kind prometheus --address https://prometheus.example.com
```

Addresses on private networks are allowed, and loopback addresses with `--allow-this-host`. A redirect is not followed,
so the address is the one that answers.

### Before a device is switched off

The power dialog shows what the clusters said last of each device it switches off or restarts: the node, its state, the
jobs or pods on it, and when the cluster said so. A Kubernetes or a Slurm whose setting "Take nodes out of work before
their devices are turned off" is on (`--drain yes`, off unless it is turned on) lets an order take the node out of work
first. The power dialog has that chosen; `dcimsum power` asks for it with `--drain`, and the API and MCP with `drain`.
The time to wait for the node to empty is 60 minutes, unless the order gives another with `--drain-wait MIN` or
`drain_wait_min`. A Slurm node is drained with a reason such as `dcimsum: shutdown by alice`; a Kubernetes node is
cordoned with the annotation `dcimsum/cordoned-by` and its pods are evicted as `kubectl drain` evicts them: those of
DaemonSets and the mirrors of static pods stay, and the Eviction API keeps to the pods' disruption budgets. A pod that
no controller manages is not evicted, and the order fails with its name. The device is switched once its node runs
nothing more; a node that still runs work when the time to wait is up fails the order with `not_empty`, and the dialog
asks again. A cluster that refuses the token or the account while dcimsum waits, as one that may cordon and not evict
does, fails it at once with `not_drained`, without waiting out the time, and so does one that refuses to take the node
out. An order that ends without switching anything, so also one stopped by hand, puts back at once the nodes it took
out, and its steps and its detail say so; only a server that stops meanwhile leaves them out. An order that turns the
device on again puts back what dcimsum took out when it asks for that: the power dialog has it chosen, `dcimsum power`
asks with `--put-back`, and the API and MCP with `put_back`. It resumes the Slurm node or uncordons the Kubernetes node,
once the node answers its cluster. After an order that started the machine, only an answer of the machine that started
counts, as a cluster goes on showing a node that went away for minutes: dcimsum waits until the node's boot time in
Slurm or its boot id in Kubernetes is new, or until the cluster was seen to lose the node. A node that was not seen to
start again within 20 minutes stays out of work, and its step says so. A node that someone else drained or cordoned
stays as it is. The device's page, `dcimsum power put-back NAME` and MCP's `put_back_nodes` put the nodes back on their
own.

`kubectl uncordon` leaves annotations on the node, so dcimsum ties its mark to the one cordon it made: beside
`dcimsum/cordoned-by` it writes `dcimsum/cordoned-at` with the time by the API server's clock, and a cordon is its own
only while the taint `node.kubernetes.io/unschedulable` that Kubernetes adds to a cordoned node was added within two
minutes of that time. A cordon without that taint is left to whoever made it. Once dcimsum sees a node with its mark
take pods again, in a reading or while it waits for the node to empty, it takes the mark off.

Every step is in the order's record and in the audit log as `device.power_drain`, `device.power_wait` and
`device.power_put_back`.

The token of a Kubernetes needs these rights besides those for reading:

```yaml
# dcimsum-drainer.yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: dcimsum-drainer
rules:
  - apiGroups: [""]
    resources: [nodes]
    verbs: [patch]
  - apiGroups: [""]
    resources: [pods/eviction]
    verbs: [create]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: dcimsum-drainer
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: dcimsum-drainer
subjects:
  - kind: ServiceAccount
    name: dcimsum-reader
    namespace: kube-system
```

```sh
kubectl apply -f dcimsum-drainer.yaml
dcimsum clusters set gpu --drain yes
```

In a Slurm, `scontrol update` is run on the same machine with the same account, which then has to be root, the
`SlurmUser`, or a user with the admin level `admin` in the accounting database (`sacctmgr modify user NAME set
adminlevel=admin`): Slurm lets an `operator` change jobs and reservations, and no node. The jobs on each node are
counted with `squeue`, which needs no rights.

```sh
dcimsum clusters set hpc --drain yes
```

## Following a NetBox

A NetBox can be imported once, or followed: read every hour, every day or every week, or only when someone asks. An
admin adds one on the Import and export page, or here:

```sh
dcimsum netbox add main --address https://netbox.example.net --token-file token --every 24h --dry-run
dcimsum netbox add main --address https://netbox.example.net --token-file token --every 24h
```

`--dry-run` reads the NetBox and says what would come in, and stores nothing. The token is of a NetBox user who can read
DCIM and IPAM; nothing is changed in the NetBox. Versions 4 of NetBox are read. Sites, locations, racks, roles, devices,
cables, networks and reserved addresses come in, and each is known by its number in NetBox from then on, so that one
renamed there is renamed here.

The custom fields of NetBox's devices and racks become [custom fields](features.md#custom-fields) here, with their
values:

| Type in NetBox | Here |
|:---|:---|
| Text, Text (long) | text |
| Integer, Decimal | number |
| Boolean | yes or no |
| Date | date |
| Date & time | text, as NetBox writes it |
| URL | link |
| Selection | choice, by the labels of the choice set |
| Multiple selection, Object, Multiple objects, JSON | text: the labels or names with commas between them, or the JSON |

Those that are there already are filled in as they are, and one that was deleted here is not made again. A choice that
got another name here is still that choice when NetBox says the old one. A value that the field here does not take, as
one of a choice that was taken away, is left out by itself: the rest of the device comes in, and a note names the value
and what has it. A field that NetBox hides from its own pages does not come over. NetBox shows its custom fields only to
a user who may view `extras > custom field`, and for the choices `extras > custom field choice set`; without that right
the values are left out, and a note says so.

The tenant of a rack or a device becomes its [team](features.md#teams-and-places), by the tenant's name and with its
description. A device whose tenant is that of its rack is of the rack's team, and follows it. Tenant groups are left
out. NetBox shows its tenants to a user who may view `tenancy > tenant`; without that right the teams have the names
that stand on the racks and devices.

What a run does with a value that is different on the two sides is a setting:

| Values changed in dcimsum | `--differences` | What a run does |
|:---|:---|:---|
| Keep | `keep` | A value that came from NetBox follows it. One that someone changed here since stays, and the run names it. |
| Replace with the value of NetBox | `netbox` | Every value that NetBox has becomes NetBox's, and what was deleted here comes back. A value entered here stays where NetBox has none. |
| Change nothing, only add new items | `add` | What is new comes in, and nothing that is there changes. |

A run never deletes anything. What is in NetBox no more is named with the day it was missed first, and someone here
decides. What cannot come in, such as a device without a name, is named with the reason and left out; with `--partly no`
a run with any such thing stores nothing.

Collection sends passwords to the addresses of devices, and whoever may write to the NetBox chooses them. A device whose
address came from there therefore waits until an admin confirms it, on its page or for many at once in the list of
devices. `--trust-addresses yes` confirms the addresses of that NetBox once and for all.

Each run is a job, and an entry in the audit log when it changed something. `dcimsum netbox report main` says what the
last one did, thing by thing, and `dcimsum netbox preview main` what the next one would do. A NetBox that cannot be read
is tried again after an hour and counted on the dashboard.

## Importing from openDCIM

The data centers, cabinets, devices and connections of an openDCIM 26.01 or 26.02 come in through its API. An admin
stores the openDCIM on the Import and export page, or here:

```sh
dcimsum opendcim add north --address https://dcim.example.net --user dcimsum --secret-file password
dcimsum opendcim try north
dcimsum opendcim preview north
dcimsum opendcim import north
```

The account is an openDCIM user with Read/Report Access (Global), set in openDCIM's User Administration; nothing is
changed in openDCIM. How it signs in depends on how openDCIM signs people in:

| openDCIM's Authentication | `--sign-in` | The secret |
|:---|:---|:---|
| Apache, the default: the web server in front of openDCIM asks for a user name and password | `basic` | The password the web server takes for that user |
| LDAP, AD, Saml or OIDC: openDCIM signs people in itself | `key` | The user's API Key, shown on the user's page in User Administration after Generate New Key |

`--ca-file` gives the certificate of the authority that signed openDCIM's, or that certificate itself, and
`--insecure yes` reads an openDCIM whose certificate cannot be checked, such as a self-signed one. The password or key
is sealed when it is stored and goes only to the address, user, way of signing in, certificate authority and check of
the certificate it was given for: with another one it has to be given again. `--weights kg` is for an openDCIM whose
Measurement Units are Metric; with English, the default, weights are in pounds.

openDCIM's API does not say which custom attributes there are, so those to bring are named by their labels, one
`--attribute` each or in the form. Each goes into the [custom field](features.md#custom-fields) of the same name, or
into a new one of text; define it first, with the same name, for a date, a number or a choice.

A data center becomes a site and each of its zones a room. A cabinet stands in its zone's room, where the data center's
drawing has it, turned as its front faces there, when every cabinet of the room is on the drawing; otherwise the racks
of the room stand in rows. Devices keep their units, also in a cabinet numbered from the top, devices in a chassis take
its bays, and a PDU gets its volts and phases from the breaker it is on. Power panels hang in the room the drawing or
their PDUs put them in, a top panel that feeds others is their power source, and a PDU's breaker is a circuit of its
panel with the PDU on it, named by its poles as openDCIM names it. A device's warranty end and warranty company come in;
the days it was made and installed are left out, as dcimsum keeps the day a device was bought, and a note for each of
the two says how many devices had it. A patch panel's ports are pairs, F1 to Fn and R1 to Rn, and connections between
ports and power connections become cables. What dcimsum keeps no record of is named in a note. Things are matched by
name, and an openDCIM object that cannot come in, such as a second device with a name that is taken, is named with the
reason; with any such object nothing is stored, unless `--skip-problems` leaves those out. `--update` also changes what
is here to what openDCIM has, and `--create-missing` makes the sites, rooms, racks and roles that things name and that
neither openDCIM nor dcimsum has. Every import is in the audit log under the openDCIM's name.

## The serial port behind a jump host

IPMI's Serial over LAN is UDP, which no SSH host passes on. A BMC behind a jump host is therefore asked for the serial
port over SSH, on its own command line, with the device's BMC credential. Elsewhere that way can be picked in the
console's menu, with `--over ssh` of `dcimsum console --serial`, or `way` of the API.

| BMC | How its serial port is opened | How it is left |
|:---|:---|:---|
| Dell iDRAC | SSH on port 22, then `console com2` | Enter, Esc, T |
| HPE iLO 5 | SSH on port 22, then `start /system1/oemHPE_vsp1` | Esc, ( |
| Lenovo XClarity Controller | SSH on port 22, then `console 1` | Esc, ( |
| OpenBMC | SSH on port 2200, which is the serial port | the connection is closed |

This was written to the makers' guides and tried against pretend BMCs, not on real ones. The maker is told from what
the BMC and the machine said when they were collected, or else from the manufacturer on record. For other makers the
BMC's command line opens, and the order for the port can be typed there. dcimsum sends the keys that leave the port when
the console ends. SSH has to be turned on in the BMC, at the port in the table or at the one in **BMC SSH port** of the
device, for a BMC whose SSH was moved or is behind a forwarded port.

## Graphical consoles

A device's graphical console is the KVM of its BMC. The dcimsum server connects to it, through the BMC's access path
when it has one, signs in, and passes the screen on to the page; the browser never reaches the BMC. It speaks two ways:

- VNC, on TCP port 5900 of the BMC address, or 5901 for an iDRAC, unless an admin gives another port. It signs in with
  the password of the device's BMC credential, or with a VNC password typed when it is opened, which is used once and
  not kept. VNC keeps the first eight characters of a password. An iDRAC has nothing at the port until its VNC server is
  turned on, under Configuration, Virtual Console, where it also gets a password of its own.
- OpenBMC's KVM, a WebSocket at `/kvm/0` of the BMC's HTTPS server on the port of the BMC address, signed in to with
  the device's BMC credential. The certificate is checked as for Redfish. Another port is taken only where dcimsum
  trusts that port's certificate already, as the account goes with the request.

The setting `console.role` says who may open one, as for the other consoles. One ends when its page closes, after
`console.idle_min` minutes without a key or a move of the pointer, and when its opener's role no longer allows consoles.
A person has at most 4 open, the server 32. Where a BMC's Redfish says that it has a graphical console, the device page
also links to the BMC's own console page, unless the BMC is behind an access path: a browser does not go through one.

## Switching PDU outlets

A device without a BMC is turned on, off and off and on again by switching the PDU outlets its power cables go to.
A device with a BMC can be switched that way too, chosen in the power dialog, with `--outlets` of `dcimsum power`,
or `via` of the API and of MCP's `set_power`. A PDU's page switches one of its outlets, as does `--outlet N` with the
PDU named. The orders take the same role, confirmation and audit entries as those given to a BMC, and the
nodes of a device can be taken out of work before them in the same way. Once the nodes are empty the power cables are
read again, and when they go to other outlets than before the wait, nothing is switched. One outlet of a PDU is
switched without that: the order is the PDU's, which is a node of no cluster, so drain and put back are refused with
it, and a device is drained by ordering the device itself through its outlets.

The outlets switched are those at the PDU end of the device's power cables, so the cables have to be on record and
the PDU has to be collected over SNMP. An outlet takes one cable however it is written (7, Outlet 7 and outlet-07 are
one), a device does not become a PDU while two of its cables are in one outlet, and an order is refused while another
device's cable is on record in one of the outlets it would switch. The PDU switches with a credential of its own, given
on its page or by a rule on the Access page under the purpose `snmp_write`: an SNMP v2c community the PDU writes with,
or an SNMP v3 user it lets write. The credential for reading (`snmp`) is not used to write.

| PDU | Order (SET) | State read back |
| --- | --- | --- |
| APC, rPDU2 (PowerNet-MIB) | `rPDU2OutletSwitchedControlCommand`, 1.3.6.1.4.1.318.1.1.26.9.2.4.1.5: 1 on, 2 off, 3 reboot | `rPDU2OutletSwitchedStatusState`, 1.3.6.1.4.1.318.1.1.26.9.2.3.1.5: 1 off, 2 on |
| APC, older rPDU (PowerNet-MIB) | `rPDUOutletControlOutletCommand`, 1.3.6.1.4.1.318.1.1.12.3.3.1.1.4: 1 on, 2 off, 3 reboot | `rPDUOutletStatusOutletState`, 1.3.6.1.4.1.318.1.1.12.3.5.1.1.4: 1 on, 2 off |
| Raritan (PDU2-MIB) | `switchingOperation`, 1.3.6.1.4.1.13742.6.4.1.2.1.2: 0 off, 1 on, 2 cycle | `outletSwitchingState`, 1.3.6.1.4.1.13742.6.4.1.2.1.3: 7 on, 8 off |
| Vertiv Geist (VERTIV-V5-MIB) | `pduOutletSwitchControl`: 2 on, 4 off, 6 reboot | `pduOutletSwitchState`: 1 on, 2 off |
| Vertiv Liebert (LIEBERT-GP-PDU-MIB) | `lgpPduRcpEntryControl`: 0 off, 1 on, 2 cycle-power | `lgpPduRcpEntryPwrState`: 1 off, 2 on |
| Eaton (EATON-EPDU-MIB) | `outletControlOnCmd`, `outletControlOffCmd`, `outletControlRebootCmd`: 0, which is now | `outletControlStatus`: 0 off, 1 on |
| Server Technology (Sentry3-MIB) | `outletControlAction`: 1 on, 2 off, 3 reboot | `outletStatus`: 0 off, 1 on |
| Server Technology (Sentry4-MIB) | `st4OutletControlAction`: 1 on, 2 off, 3 reboot | `st4OutletState`: 1 on, 2 off |
| CyberPower (CPS-MIB, both lists) | `ePDU2OutletSwitchedControlCommand`, `ePDUOutletControlOutletCommand`: 1 on, 2 off, 3 reboot | `ePDU2OutletSwitchedStatusState`, `ePDUOutletStatusOutletState`: 1 on, 2 off |
| Panduit (PANDUIT-MIB) | `pdug5OutletControlOnCmd`, `OffCmd`, `RebootCmd`: 0, which is now | `pdug5OutletControlStatus`: 1 off, 2 on |
| Enlogic (ENLOGIC-PDU2-MIB) | `pduOutletSwitchedControlCommand`: 1 off, 2 on, 5 reboot | `pduOutletSwitchedStatusState`: 0 off, 1 on |
| Tripp Lite (TRIPPLITE-PRODUCTS) | `tlpPduOutletCommand`: 1 off, 2 on, 3 cycle | `tlpPduOutletState`: 1 off, 2 on |

The lists of APC and Raritan are the makers' documents, held against recorded answers, and those of the others the
documents alone.

Off and on again is the PDU's own reboot of the outlet, which waits the time set on the PDU (APC
`rPDU2OutletSwitchedConfigRebootDuration` or `rPDUOutletConfigRebootDuration`, Raritan
`outletPowerCyclingPowerOffPeriod`, and the reboot delay of the others, which Tripp Lite does not tell). Each outlet is
read back after the order, until it is in the state asked for or the wait for it is over, and the order is done when
every outlet is. A device on outlets of several PDUs has all of them switched at once. Every PDU is reached with its
`snmp_write` credential and its outlets are read first, and before the nodes are taken out of work when the order does
that: a PDU that does not answer, refuses the credential, switches no outlets or lacks one of the device's stops the
order before anything is switched. A PDU that refuses the order itself after another took it leaves the device switched
on one side only. An off or an off and on then switches back on what went off, and an order whose outlets could not all
be put back ends as `half_switched` with the outlets left switched in its detail. A PDU takes one order at a time.

## MCP clients

Agents and editors that speak the Model Context Protocol find dcimsum's tools at `/mcp`, or start `dcimsum mcp`.
[dcimsum as an MCP server](mcp.md) has both, with the form several clients take them in.
