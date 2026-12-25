// What an import could not take in, in the page's words: one line for each thing that is wrong, with
// every place it is wrong at.
import type { S } from "../../api/client";
import { customWords, useFieldNames, useFieldOf } from "../../components/Custom";
import { ServerWords } from "../../components/Bits";
import { useT } from "../../i18n";

// The kinds of field a refused value can be in, by the field's name (the last part of a path
// such as interfaces[2].address): each has a sentence of its own on the page.
const addressFields = new Set(["host_ip", "bmc_address", "snmp_address", "address", "mgmt_address", "network"]);
const choiceFields = new Set(["kind", "status", "face", "bay", "bmc_protocol", "pdu_phases", "bmc_tls", "purpose", "match", "side", "stand_side", "snmp_enabled", "auth_protocol", "priv_protocol"]);
const numberFields = new Set(["position_u", "height_u", "bays", "pdu_volts", "pdu_amps", "pdu_outlets", "power_inlets", "u_height", "ssh_port", "bmc_ssh_port", "length_m", "priority", "collect_interval_min", "x", "y", "width", "depth"]);
function fieldKind(field: string): "address" | "choice" | "number" | "text" {
  const last = field.split(".").pop()!.replace(/\[\d+\]$/, "");
  return addressFields.has(last) ? "address" : choiceFields.has(last) ? "choice" : numberFields.has(last) ? "number" : "text";
}

// The page's own words for a problem, by its code. What is in the way is named under them; the
// server's English sentence, where it carries what the words cannot, opens under them on demand.
// A refused value is said by the kind of its field, with the value itself beside it.
function useProblemWords() {
  const { t } = useT();
  const customOf = useFieldOf();
  return (p: S["ImportProblem"]): { text: string; detail?: string; said?: string; value?: string } => {
    const own = (key: string) => (t(key) === key ? "" : t(key));
    // What NetBox could not give is said in the page's words for its code, and always with the
    // server's words to open under it: they name what to put right in NetBox (where a device with no name
    // is, the other end of a cable, the id of the one with the same name), which the page's words
    // cannot. Said as a sheet's rows are, a device with no name was a row with no name, and a
    // cable to a circuit had a value too long.
    if (p.entity === "netbox") {
      const text =
        p.code === "invalid" && p.field === "name"
          ? t("transfer.problem.no_name_netbox")
          : p.code === "not_found"
            ? t("transfer.problem.netbox_gone")
            : own(`error.${p.code}`) || t("admin.field.invalid");
      return { text, said: p.message };
    }
    // The same for openDCIM, whose sentences name the openDCIM object to put right and the field
    // there (Label, Location), which the page's words cannot.
    if (p.entity === "opendcim") {
      const text =
        p.code === "invalid" && ["Name", "Label", "Location"].includes(p.field ?? "")
          ? t(p.field === "Label" ? "opendcim.problem.no_label" : "opendcim.problem.no_name")
          : p.code === "not_found"
            ? t("transfer.problem.netbox_gone")
            : own(`error.${p.code}`) || t("admin.field.invalid");
      return { text, said: p.message };
    }
    switch (p.code) {
      case "required":
        // No name given and none there: the row needs one.
        if (p.field === "room" || p.field === "site") return { text: t(`transfer.problem.no_${p.field}`) };
        return { text: t("error.required"), said: p.message };
      case "not_found":
        return { text: p.field ? t("transfer.problem.no_such") : t("error.not_found"), value: p.value || undefined };
      case "duplicate":
        // A sheet's rows with one name are listed together, with the name under them.
        return { text: t(p.row ? "transfer.problem.same_name" : "transfer.problem.ambiguous"), value: p.value || undefined, said: p.value ? undefined : p.message };
      case "ambiguous":
        return { text: p.field === "room" || p.field === "site" ? t(`transfer.problem.which_${p.field}`) : t("transfer.problem.ambiguous"), value: p.value || undefined };
      case "changed":
        // An example thing someone changed is theirs now: the removal leaves it, and with it all.
        return { text: t("transfer.problem.changed") };
      case "in_use": {
        // "...: device cn02, device my-box" names what is in the way.
        const names = p.message.includes(": ") ? p.message.slice(p.message.indexOf(": ") + 2) : "";
        return { text: t("error.in_use"), detail: names || undefined };
      }
      case "not_number":
      case "not_units":
      case "units_height":
        // A cell of a sheet that could not be read, with what it was.
        return { text: t(`transfer.problem.${p.code}`), value: p.value || undefined };
      case "invalid": {
        // A name that is not there: a device's name has a word of its own, and a site or a rack
        // of a file was said to be a row with no device name.
        if (p.field === "name" && !p.value) return { text: t(p.entity === "device" ? "transfer.problem.no_name" : "transfer.problem.no_name_other") };
        if (!p.field) return { text: t("error.invalid"), said: p.message };
        // A custom field is of a kind that its name does not say. What there is to pick from is said with it: whoever
        // reads this has a sheet before them, and no list.
        const f = customOf(p.field);
        if (f)
          return {
            text: f.kind === "choice" ? t("transfer.problem.custom.choice", { choices: (f.choices ?? []).join(", ") }) : f.kind === "boolean" ? t("transfer.problem.custom.boolean") : customWords(t, [f], `fields.${f.key}`, p.code)!,
            value: p.value || undefined,
          };
        // A text refused without its value (too long, say) keeps the server's words.
        return { text: t(`transfer.problem.invalid.${fieldKind(p.field)}`), value: p.value || undefined, said: p.value ? undefined : p.message };
      }
      case "overlap":
        // What stands in the place, by name.
        if (p.value) return { text: t("transfer.problem.overlap"), value: p.value };
        return { text: t("error.overlap") };
      default: {
        // A code with no words of its own is still said in the page's language; the server's
        // English goes under it, as for a value that is not right.
        const words = own(`error.${p.code}`);
        if (!words) return { text: t("admin.field.invalid"), said: p.message };
        return { text: words };
      }
    }
  };
}

// NetBox things are named by the server kind first, as NetBox names them ("device cn01 (id 5)"):
// the kind is said in the page's language, the names and ids as they are. Shown as sent, the
// column of where was in English on a Korean page.
const netboxKinds = ["IP address", "custom fields", "custom field", "device", "rack", "cable", "prefix", "site"] as const;
export function useNetboxKey() {
  const { t } = useT();
  return (key: string) => {
    const k = netboxKinds.find((x) => key === x || key.startsWith(x + " "));
    return k ? t(`transfer.netbox.kind.${k === "IP address" ? "ip" : k.replace(" ", "_")}`) + key.slice(k.length) : key;
  };
}

// openDCIM things are named the same way ("cabinet A01 (id 3)"), and a connection by both of its
// ends' sides: the kinds are said in the page's language, the names and ids as they are.
const opendcimKinds = ["data center", "zone", "cabinet", "device", "power panel", "status", "custom attribute", "custom field"] as const;
export function useOpenDCIMKey() {
  const { t } = useT();
  return (key: string) => {
    const joined = key.match(/^(power connection|connection) of device (.+) port (.+) \(id (\d+), port (-?\d+)\)$/);
    if (joined) return t(`opendcim.key.${joined[1] === "connection" ? "connection" : "power_connection"}`, { device: joined[2]!, port: joined[3]!, id: joined[4]!, n: joined[5]! });
    const room = key.match(/^data center (.+), room (.+)$/);
    if (room) return t("opendcim.key.room", { site: room[1]!, room: room[2]! });
    const k = opendcimKinds.find((x) => key === x || key.startsWith(x + " "));
    return k ? t(`opendcim.kind.${k.replace(" ", "_")}`) + key.slice(k.length) : key;
  };
}

// useNetBoxHas says what a NetBox has, by kind, from how many objects of each were read.
export function useNetBoxHas() {
  const { t } = useT();
  const kinds = [
    ["sites", "sites"],
    ["locations", "rooms"],
    ["racks", "racks"],
    ["devices", "devices"],
    ["cables", "cables"],
    ["prefixes", "prefixes"],
    ["ip_addresses", "addresses"],
  ] as const;
  return (version: string, read: Record<string, number>) => {
    const what = kinds
      .filter(([k]) => (read[k] ?? 0) > 0)
      .map(([k, w]) => t(`transfer.holds.${w}`, { n: read[k] ?? 0 }))
      .join(", ");
    return t("transfer.netbox.has", { version, what: what || t("transfer.netbox.empty") });
  };
}

// Notes are what comes over with a change, each with where it is: in the page's words by the note's
// code, as a problem is, and in the server's for one that a newer or an older server has.
export function Notes({ notes, where }: { notes: S["ImportNote"][]; where: (key: string) => string }) {
  const text = useNoteText();
  return (
    <table className="table mt-2">
      <tbody>
        {notes.map((n, i) => (
          <tr key={i} className="[&>td]:py-1.5 [&>td]:break-words [&>td]:whitespace-normal">
            <td className="w-[34%] align-top">{where(n.key)}</td>
            <td className="align-top text-ink-2">{text(n)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

export function useNoteText() {
  const { t } = useT();
  return (n: S["ImportNote"]) => {
    const key = `import.note.${n.code}`;
    // An id is a name and no amount: 1234 and not 1,234.
    const values = Object.fromEntries(Object.entries(n.values ?? {}).map(([k, v]) => [k, typeof v === "number" && k !== "id" ? v : String(v)]));
    return n.code && t(key) !== key ? t(key, values) : n.message;
  };
}

// How many places of one problem are named before "and n more".
const PLACES = 8;

export function Problems({ problems }: { problems: S["ImportProblem"][] }) {
  const { t } = useT();
  const words = useProblemWords();
  const netboxKey = useNetboxKey();
  const opendcimKey = useOpenDCIMKey();
  const nameOf = useFieldNames();
  const fieldWords = (p: S["ImportProblem"]) => {
    const own = nameOf(p.field ?? "");
    if (own) return own;
    const device = p.entity === "device" || (p.entity === "netbox" && p.key.startsWith("device"));
    const key = p.field === "name" && !device ? "transfer.field.name_other" : `transfer.field.${p.field}`;
    return t(key) === key ? p.field : t(key);
  };
  // Where: a sheet's row by its number, the rest by their names.
  const where = (p: S["ImportProblem"]) =>
    p.row ? t("transfer.problem.row", { row: String(p.row) }) : p.entity === "netbox" ? netboxKey(p.key) : p.entity === "opendcim" ? opendcimKey(p.key) : p.key || t(`transfer.entity.${p.entity}`);
  // One thing wrong in many places is said once, with the places: a rack that is not there was
  // the same sentence for every device of a sheet.
  const groups = new Map<string, S["ImportProblem"][]>();
  // A sheet is gone down from its top: what is wrong with a cell and what the installation has against a row come from two
  // looks at it, one after the other. What is of no row comes last, in the order it came.
  for (const p of [...problems].sort((a, b) => (a.row || Infinity) - (b.row || Infinity) || 0)) {
    const id = JSON.stringify([p.entity, p.field, p.code, p.value || p.message]);
    groups.set(id, [...(groups.get(id) ?? []), p]);
  }
  return (
    <table className="table">
      <thead>
        <tr>
          <th className="w-[34%]">{t("transfer.problem.where")}</th>
          <th>{t("transfer.problem.what")}</th>
        </tr>
      </thead>
      <tbody>
        {[...groups.values()].map((same, i) => {
          const p = same[0]!;
          return (
            <tr key={i} className="[&>td]:py-1.5 [&>td]:break-words [&>td]:whitespace-normal">
              <td className="align-top">
                <div>
                  {same.slice(0, PLACES).map(where).join(", ")}
                  {same.length > PLACES && <span className="text-ink-3"> {t("detail.more", { n: same.length - PLACES })}</span>}
                </div>
                {/* The field, in the page's words when it is one of a sheet's. A device's name has
                    a word of its own; the name of anything else is a name. */}
                {p.field && <div className="text-xs text-ink-3">{fieldWords(p)}</div>}
              </td>
              <td className="align-top">
                {(() => {
                  const w = words(p);
                  return (
                    <>
                      <div>{w.text}</div>
                      {w.value && <div className="mono break-all text-ink-2">{w.value}</div>}
                      {w.detail && <div className="mono text-xs text-ink-3">{w.detail}</div>}
                      {w.said && <ServerWords text={w.said} />}
                    </>
                  );
                })()}
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}
