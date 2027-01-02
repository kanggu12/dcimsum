# Another site, or a management network

A gateway is dcimsum's own program running in a network that the server does not reach. It connects out to the server,
and the server then reaches the devices of that network from where the gateway stands: over SSH, Redfish, IPMI and SNMP,
with the consoles, the BMC screens, power and the search for new machines.

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/gateway-dark.webp">
    <img alt="On the left the dcimsum server, which decides what is read and when, keeps the credentials, has the consoles and stores what comes back. A firewall stands between it and another site, and nothing comes in through it. On the right a gateway in that site, which connects out over HTTPS. It carries SSH, Redfish, consoles and BMC screens, reads SNMP and IPMI itself and sends what they said, and goes only to the networks it was given. Behind it are a server, its BMC, the BMC of a storage and a PDU. Below, an hour of a PDU's power: the line is cut for 18 minutes, the bars of that time are those that the gateway read meanwhile, and none is missing." src="assets/gateway-light.webp" width="100%">
  </picture>
</p>

- [Start one](#start-one)
- [When it does not connect](#when-it-does-not-connect)
- [What has to be open](#what-has-to-be-open)
- [Where it goes](#where-it-goes)
- [On a long line](#on-a-long-line)
- [While the line is cut](#while-the-line-is-cut)
- [Secrets](#secrets)
- [Two for one place](#two-for-one-place)
- [Updates](#updates)
- [Options](#options)

A [jump host](collection.md#behind-a-jump-host) does it too where the server may connect to one, and only SSH and
Redfish are spoken behind it. A gateway needs no way in, takes IPMI and SNMP as well, and needs no account on a host.

## Start one

Under **Access**, **Gateways**, **Add gateway** asks for a name. Then it asks where dcimsum is as seen from there and
which networks it may go to, and makes the command to start it with, with its token in it. Run that on a Linux machine
in the other network. The page says **Connected** as soon as it is, and goes on to
[look for the devices there](features.md#network-scan).

In a container:

```sh
docker run -d --name dcimsum-gateway --restart unless-stopped --hostname "$(hostname)" \
  -e DCIMSUM_GATEWAY_TOKEN=TOKEN -v dcimsum-gateway:/data \
  ghcr.io/kanggu12/dcimsum:0.20.0 gateway --server https://dcimsum.example.com
```

As a service of a machine with systemd, with the token in the file `gateway.token`:

```sh
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/v0.20.0/dcimsum-0.20.0-linux-installer.sh | sudo sh
sudo /usr/local/bin/dcimsum gateway install --server https://dcimsum.example.com --token-file gateway.token
```

The first line [installs dcimsum](install.md) in `/usr/local/bin`, where the second one looks for it. The service runs as
a user of its own, `dcimsum-gateway`, and keeps the token in a file that only that user reads, so `gateway.token` can go.
`sudo /usr/local/bin/dcimsum gateway remove` takes the service off again. By hand it is `dcimsum gateway` with the same
options.

In a cluster the [Helm chart starts it](kubernetes.md#a-gateway-in-a-cluster), with `gateway.enabled`.

From a terminal that is [signed in](guide.md), `dcimsum gateways add "Plant 2"` adds one and prints its token with these
commands, and `dcimsum gateways` lists them. An [agent](mcp.md) has `list_gateways`, `save_gateway` and
`delete_gateway`.

**The devices behind it** are those whose access path begins at it. Adding a gateway adds such a path with its name,
which goes on having the name of the gateway when that is changed.
Pick it in a device, for many at once with **Change** in the list of devices, or in the search. The number of devices on
the gateway's line leads to them. A path can go on through jump hosts from there. A device whose SNMP has an address of
its own is asked at that from the gateway too.

## When it does not connect

The gateway says why in its log: `docker logs dcimsum-gateway`, `sudo journalctl -u dcimsum-gateway` for the service, or
`kubectl logs statefulset/dcimsum-gateway` in a cluster. It goes on trying, so what is put right on the server's side
needs no new start. `dcimsum status` beside it says whether it is connected. When it is, `docker ps` says `healthy`, and
its pod in a cluster is ready.

| It says | What to do |
| --- | --- |
| `the server does not take the token` | The token was replaced, or its gateway was deleted: make a new one on the gateway's page |
| `certificate signed by unknown authority` | Give the file of the company's CA with [`--ca-file`](#what-has-to-be-open) |
| `cannot validate certificate for …` | The certificate is for a name: give that with `--server`, and not the address |
| `what is in front of dcimsum does not pass on WebSockets` | The reverse proxy needs [the two lines for them](running.md#behind-a-reverse-proxy) |
| `no such host`, `connection refused`, `i/o timeout` | The address, or a firewall in between. `curl -I` to it from the same machine shows the same |
| `the server sends on to …` | Give that address with `--server` |
| `This server collects from no device` | The server runs with `--no-collect`, and takes no gateways |

## What has to be open

From the gateway to the server, the port that people open dcimsum at. It is one WebSocket, `/api/v1/gateway/link`, so a
reverse proxy in front has to pass WebSockets on, as it does for the consoles. Nothing has to be open towards the
gateway. A proxy on the way out is taken from `HTTPS_PROXY`: `-e HTTPS_PROXY=http://proxy.example.com:3128` for the
container, and `sudo systemctl edit dcimsum-gateway` with this for the service:

```ini
[Service]
Environment=HTTPS_PROXY=http://proxy.example.com:3128
```

The server's certificate is checked. For one of a CA that the machine does not know, `--ca-file` names the file of the
CA. A container has to be given that file too, and everybody has to be able to read it, as the program is not root
there:

```sh
docker run … -v /etc/ssl/company-ca.pem:/ca.pem:ro … gateway --server https://dcimsum.example.com --ca-file /ca.pem
```

A server at `http://` is refused unless `--insecure` says that this is meant.

## Where it goes

To private networks alone: 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16 and fc00::/7. With `--allow 10.40.0.0/16`, which
can be given several times, it goes to those networks and no others, whatever the server asks. `--allow private` names
the private ones, to have others beside them. When it is started with other networks, the devices that it refused before
are read again within a minute.

It never goes to the machine that it runs on, nor to link-local addresses, where clouds have the credentials of their
machines, nor to the other addresses that AWS, Google, Alibaba, Oracle and Azure are known to use for that. A name is
looked up at the gateway, and the address that it has there is what is looked at. A connection test says of a device
that it is not allowed. To read the machine of a gateway as well, run the gateway in a container there.

Name the networks that the devices are in. The private ones are wide: in a container, the machine that it runs on is
among them, at 172.17.0.1 or the like, with whatever listens there.

## On a long line

SNMP and IPMI ask for one value after the other, and wait for each. The gateway makes those readings itself, by the same
code as the server, and sends only what came of them. This is how long a full reading took, by the time that a packet
needs there and back between the two:

| | at the gateway: 1 ms | 20 ms | 100 ms | from the server: 1 ms | 20 ms | 100 ms |
| --- | --- | --- | --- | --- | --- | --- |
| A PDU over SNMP | 0.04 s | 0.1 s | 0.3 s | 0.2 s | 2.5 s | 11.7 s |
| A switch with 24 ports over SNMP | 0.03 s | 0.1 s | 0.3 s | 0.1 s | 1.3 s | 6.1 s |
| A UPS over SNMP | 0.03 s | 0.1 s | 0.2 s | 0.1 s | 0.6 s | 2.9 s |
| A BMC over IPMI | 0.1 s | 0.1 s | 0.4 s | 0.3 s | 3.0 s | 14.1 s |

SSH and Redfish are read from the server through the gateway: a server took 1.3 s and 2.3 s at 1 and 100 ms, a BMC over
Redfish 0.2 s and 6.3 s. They were measured in the [lab](../lab/README.md), with a delay put between the two.

## While the line is cut

The gateway goes on with the short readings at the intervals that you set, and hands them over once the server is there
again. Each is stored at the time that it was made, so the graphs have no gap, and a fault of that time begins when it
did. Nobody is alerted of one that was over by then.

SNMP and IPMI go on in any case. SSH and Redfish do so with **Keep reading over SSH and Redfish while cut off**, which
each gateway has.

It keeps 24 hours, and 64 MiB at most, which is a day of some 260 devices read every five minutes. The oldest go first.
A gateway that is started while the server is away has no secrets yet, and reads nothing until it was connected once.

For dcimsum a gateway that is away is one issue, **Gateway not connected**, after two minutes. The devices behind it
have none of their own for that, and their pages say why they are not read.

## Secrets

What goes through the gateway over SSH and Redfish is encrypted between the server and the device, passwords among it,
and a password is sent only to a machine that shows the host key or certificate that dcimsum trusts. A device that was
read before is held against the one that it had then, also when it moves behind a gateway: another one is shown under
**Access**, **Keys**, and nothing is sent until an admin has looked. A device that was never read is trusted at first
sight. Whoever holds the gateway at that moment can answer in its place and is given its password, so compare the
fingerprints of new devices on that page with those of the machines.

The secrets for SNMP and IPMI go to the gateway with each reading, over the encrypted line, and are held for that
reading, and for going on while the line is cut, in its memory. With the setting above, those for SSH and Redfish are
too. None is written to a disk there.

What the gateway sends into its own network is what the protocols are: SNMP 2c has its community in plain text on that
network, as it would from anywhere.

The token is what a gateway is known by, and whoever has it is given the secrets for SNMP and IPMI behind it. When one
connects from an address that it never had before, that is an issue for a day, **Gateway connected from a new address**,
and its page has the addresses so far. **Make a new token** ends the one before at once, and a gateway that is not taken
any more lets go of every secret it holds, as it does after a day without the server. That is for a gateway that does
what it is told: once a machine is in someone else's hands, change the secrets of the devices behind it as well.

## Two for one place

Start the same command with the same token on a second machine. Both are connected, eight at the most, and when one
goes, the next one takes over. The gateway's page has each of them with where it is, and where it goes when that is
another place. Of 474 connections that were asked for one after the other while one of two was stopped and one killed,
none failed.

With [several servers of dcimsum](running.md#several-servers) a gateway needs the address that people use, or `--server`
for each of them: it is passed on to the one that collects. When that server was killed, the gateway was linked to the
next one after 10 seconds, and after 1.6 when it was stopped.

## Updates

Update the server first, and then the gateways. With two versions everything works, but SNMP and IPMI are read from the
server meanwhile, and nothing is read while the line is cut. The list of gateways has the version of each that differs.

A service is brought up to date by the installer of the new release, as root, and the install without options, which keeps
what it was given:

```sh
curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/v0.20.0/dcimsum-0.20.0-linux-installer.sh | sudo sh
sudo /usr/local/bin/dcimsum gateway install
```

A container is started anew from the new image. Its volume has the token and the networks that it may go to, so neither
has to be named again. `--ca-file` does, with the file:

```sh
docker rm -f dcimsum-gateway
docker run -d --name dcimsum-gateway --restart unless-stopped --hostname "$(hostname)" -v dcimsum-gateway:/data \
  ghcr.io/kanggu12/dcimsum:0.20.0 gateway --server https://dcimsum.example.com
```

One [in a cluster](kubernetes.md#a-gateway-in-a-cluster) is brought up to date with `helm upgrade`.

## Options

| Option | Variable | |
| --- | --- | --- |
| `--server` | `DCIMSUM_GATEWAY_SERVER` | The address of dcimsum. Given several times, the next one is tried when one does not answer |
| `--token-file` | `DCIMSUM_GATEWAY_TOKEN_FILE` | The file with the token. `DCIMSUM_GATEWAY_TOKEN` has the token itself, and is kept in the data folder, with the networks, once the server took it |
| `--allow` | `DCIMSUM_GATEWAY_ALLOW` | A network that it goes to, in place of the private ones, which are `private` |
| `--ca-file` | `DCIMSUM_GATEWAY_CA_FILE` | The CA of the server's certificate |
| `--insecure` | `DCIMSUM_GATEWAY_INSECURE` | Take a server at `http://` |
| `--data` | `DCIMSUM_DATA` | Where it keeps what it reads while the line is cut, and a token that came in the variable |
| `--log-level`, `--log-format` | `DCIMSUM_LOG_LEVEL`, `DCIMSUM_LOG_FORMAT` | As the server has them |
