// How a token is used, over the list of them: a first command that calls the API, and what an agent or an editor takes. With the
// documents of the API they left a low window room for three of its rows.
import { CodeBlock } from "../../components/Code";
import { useT } from "../../i18n";
import { at } from "../../lib/base";

export function Ways() {
  const { t } = useT();
  const origin = window.location.origin;
  return (
    // The two panes share their rows: a description of one line beside one of two put the boxes out of line.
    <div className="mb-5 grid gap-4 low:mb-4 lg:grid-cols-2">
      <CommandPane title={t("apidoc.call")} body={t("apidoc.call.body")} text={`curl -H "Authorization: Bearer $DCIMSUM_TOKEN" \\\n  '${origin}${at("/api/v1")}/devices'`} />
      {/* The same for agents and editors, whose clients take an address and the token's header. */}
      <CommandPane title={t("apidoc.mcp")} body={t("apidoc.mcp.body")} text={`${origin}${at("/mcp")}\nAuthorization: Bearer $DCIMSUM_TOKEN`} />
    </div>
  );
}

// CommandPane is a pane with a command to copy. Its three parts are rows of the grid it is in, so that two panes side by side
// line up.
function CommandPane({ title, body, text }: { title: string; body: string; text: string }) {
  return (
    <section className="panel row-span-3 grid min-w-0 grid-rows-subgrid gap-0 px-4 pt-4 pb-5 sm:px-5 low:pt-3 low:pb-4">
      <h2 className="mb-1">{title}</h2>
      <p className="mb-3 text-ink-2 low:mb-2.5">{body}</p>
      {/* Line for line as it is copied: broken to fit a phone, the address stood a line below its indent. */}
      <CodeBlock lines text={text} />
    </section>
  );
}
