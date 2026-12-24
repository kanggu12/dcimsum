# Security

## Reporting a vulnerability

Report a security problem privately: on GitHub, open the repository's **Security** tab and choose **Report a
vulnerability**.

Say what an attacker can do, how to reproduce it, and which version you ran (a release tag or a commit). The
maintainer replies, agrees on a fix with you, and publishes an advisory with the fixed release. It credits you unless
you ask otherwise.

The latest release and `main` get security fixes.

## What matters most

dcimsum keeps the passwords and keys that reach the servers and BMCs of a server room, and connects to those devices
with them. Report any of these:

- reading or changing anything without signing in, or more than the role allows;
- a stored password or key coming out in the clear: through the API, an export, the audit log, the server's log or a
  page;
- making the first admin of a new installation without its setup code;
- a page, a link or a file that makes a signed-in person's browser change something they did not ask for, or run
  script from a name or a note someone else wrote;
- a credential sent to a device it is not set for, or a connection that goes on to a host or BMC whose key or
  certificate changed;
- an answer from a device (the probe's output over SSH, a Redfish, IPMI or SNMP reply) or an imported file that makes the
  server run a command, read or write a file, or hang, crash or run out of memory;
- a request that keeps the server from answering others.

Credentials are sealed with `secret.key` in the data folder, and the API takes them but never gives them back: an
export and a backup hold them sealed or not at all. Host keys and BMC certificates are trusted the first time they are
seen, and a different one later is refused until an admin accepts it.
