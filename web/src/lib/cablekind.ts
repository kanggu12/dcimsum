// What a cable is by what it is plugged into, for one whose kind nobody has picked: the server takes
// the same for a cable written without a kind (internal/store/cables.go).

// network is how a port of a PDU or a UPS that is no outlet is named: the one it is on the network
// with, or its console.
const network = /^\s*(?:eth|en[opsx]?\d|lan|net|nic|mgmt|management|wan|ser|con|com|usb)/i;

// feeds is whether devices of a kind have outlets.
export const feeds = (kind?: string) => kind === "pdu" || kind === "ups";

// ownKind is power for a cable with an end in an outlet, and nothing for others.
export const ownKind = (ends: { kind?: string; port: string }[]): "power" | undefined => (ends.some((e) => feeds(e.kind) && !network.test(e.port)) ? "power" : undefined);
