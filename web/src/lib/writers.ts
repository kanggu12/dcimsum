// What writes numbers and times for a language. Making one takes the browser 10 to 30 µs and using
// one less than 1: a page of a few thousand numbers spent 100 ms on making the same few again.
// They are kept for as long as the page is open, one for each language and way of writing.
const numbers = new Map<string, Intl.NumberFormat>();
const times = new Map<string, Intl.DateTimeFormat>();
const agos = new Map<string, Intl.RelativeTimeFormat>();

function kept<T>(all: Map<string, T>, tag: string, how: object, make: () => T): T {
  const key = tag + JSON.stringify(how);
  let w = all.get(key);
  if (!w) all.set(key, (w = make()));
  return w;
}

export const numberWriter = (tag: string, how: Intl.NumberFormatOptions = {}) => kept(numbers, tag, how, () => new Intl.NumberFormat(tag, how));

// One for a time zone the browser does not know throws, as making it does.
export const timeWriter = (tag: string, how: Intl.DateTimeFormatOptions) => kept(times, tag, how, () => new Intl.DateTimeFormat(tag, how));

export const agoWriter = (tag: string) => kept(agos, tag, {}, () => new Intl.RelativeTimeFormat(tag, { numeric: "auto", style: "short" }));
