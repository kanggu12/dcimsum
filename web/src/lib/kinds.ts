// The kinds a device can be of, in the order they are listed everywhere.
export const kinds = ["server", "switch", "storage", "pdu", "ups", "cooling", "sensor", "patch_panel", "other"] as const;
export type Kind = (typeof kinds)[number];
