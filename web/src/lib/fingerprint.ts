// The 32 bytes of a SHA-256 fingerprint as shades from 0 to 3, one for each: two keys that differ in a letter somewhere are two
// pictures that are unlike at a glance. Nothing for what is no such fingerprint.
export function shadesOf(fingerprint: string): number[] {
  const text = fingerprint.replace(/^SHA256:/, "");
  if (!/^[A-Za-z0-9+/]{43}=?$/.test(text)) return [];
  try {
    const bytes = atob(text.slice(0, 43) + "=");
    return bytes.length === 32 ? Array.from(bytes, (c) => c.charCodeAt(0) >> 6) : [];
  } catch {
    return [];
  }
}
