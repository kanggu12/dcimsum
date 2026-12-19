// save gives a file to the browser to keep under a name.
export function save(file: Blob, name: string) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(file);
  a.download = name;
  a.click();
  // The browser reads it after this turn of the page's own work.
  window.setTimeout(() => URL.revokeObjectURL(a.href), 10_000);
}

// nameOf is the file name an answer gives its body, in the form the server writes it.
export function nameOf(r: Response, other: string): string {
  const name = /filename\*=UTF-8''([^;]+)/.exec(r.headers.get("Content-Disposition") ?? "")?.[1];
  return name ? decodeURIComponent(name) : other;
}

// base64 is a file's bytes as the API takes them, read in pieces so that a large sheet does
// not overflow the call stack.
export async function base64(f: Blob): Promise<string> {
  const bytes = new Uint8Array(await f.arrayBuffer());
  let s = "";
  for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(s);
}
