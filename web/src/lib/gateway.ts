// How a gateway is started in the other network: the commands that whoever adds one is given.
export type How = "docker" | "service" | "hand";
export const hows: How[] = ["docker", "service", "hand"];

export function startGateway(how: How, { server, token, version }: { server: string; token: string; version: string }): string {
  // A build of somebody's own has no release: the newest one is as near as it gets.
  const released = /^v?(\d+\.\d+\.\d+)$/.exec(version)?.[1];
  // Without TLS the gateway refuses to begin, unless it is told that this is meant.
  const to = `--server ${server}${server.startsWith("https://") ? "" : " --insecure"}`;
  const file = `(umask 077; echo ${token} > gateway.token)`;
  switch (how) {
    case "docker":
      return [
        "docker run -d --name dcimsum-gateway --restart unless-stopped",
        `-e DCIMSUM_GATEWAY_TOKEN=${token}`,
        "-v dcimsum-gateway:/data",
        `ghcr.io/kanggu12/dcimsum:${released ?? "latest"}`,
        `gateway ${to}`,
      ].join(" \\\n  ");
    case "service":
      return [
        released ? `curl -fsSL https://github.com/kanggu12/dcimsum/releases/download/v${released}/dcimsum-${released}-linux-installer.sh | sudo sh` : "# dcimsum: https://github.com/kanggu12/dcimsum/releases/latest",
        file,
        `sudo dcimsum gateway install ${to} --token-file gateway.token`,
      ].join("\n");
    case "hand":
      return [file, `dcimsum gateway ${to} --token-file gateway.token`].join("\n");
  }
}

// The way that a key or certificate was seen on, with the gateway by its name: the server keeps it by its id.
export const wayOf = (k: { via: string; gateway: string }) => (k.gateway ? k.via.replace(/^gateway#\d+/, () => k.gateway) : k.via);
