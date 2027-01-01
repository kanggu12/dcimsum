// A text that somebody wrote, as it is read: headings, lists, tables, boxes, code and pictures out of its Markdown
// (lib/markdown.ts). The editor draws the same elements with the same style (styles/prose.css), and reads these when they are
// copied from a page and pasted into a text: what an element does not say by itself is in its data (components/editor/schema.ts).
import { Fragment, memo, useMemo, type ReactNode } from "react";
import { Link } from "react-router";
import "../styles/prose.css";
import { useT } from "../i18n";
import { at } from "../lib/base";
import { mostWide, pictureOf, read, ticked, type Block, type Run } from "../lib/markdown";
import { colours, inWords } from "../lib/shell";
import { CodeBlock, Coloured } from "./Code";

// Words with the looks they have, one around the other.
function looks(r: Run): ReactNode {
  return r.marks.reduceRight<ReactNode>((inner, m) => (m === "code" ? <code className="code">{typeof inner === "string" ? <Coloured of={inWords(inner)} /> : inner}</code> : m === "strong" ? <strong>{inner}</strong> : m === "em" ? <em>{inner}</em> : <s>{inner}</s>), r.text);
}

// A link to a page of the app goes there without reading the app again; one to another site opens beside it.
function To({ href, mention, children }: { href: string; mention?: boolean; children: ReactNode }) {
  if (href.startsWith("/"))
    return (
      <Link to={href} data-href={href} className={mention ? "mention" : undefined} data-kind={mention ? href.split(/[/?]/)[1] : undefined}>
        {children}
      </Link>
    );
  return (
    <a href={href} target={/^https?:/i.test(href) ? "_blank" : undefined} rel="noreferrer">
      {children}
    </a>
  );
}

function Words({ runs }: { runs: Run[] }) {
  const out: ReactNode[] = [];
  for (let i = 0; i < runs.length; ) {
    const href = runs[i]!.href;
    let k = i + 1;
    while (href !== undefined && runs[k]?.href === href) k++;
    const some = runs.slice(i, k);
    out.push(
      href === undefined ? (
        <Fragment key={i}>{looks(some[0]!)}</Fragment>
      ) : (
        <To key={i} href={href} mention={some.length === 1 && some[0]!.marks.length === 0 && href.startsWith("/")}>
          {some.map((r, n) => (
            <Fragment key={n}>{looks(r)}</Fragment>
          ))}
        </To>
      ),
    );
    i = k;
  }
  return out;
}

// A picture that is kept with the app, which opens by itself in the size it has.
export function Picture({ src, alt, width }: { src: string; alt: string; width: number | null }) {
  const { t } = useT();
  const of = pictureOf(src);
  if (!of) return null;
  const file = at(`/api/v1${src}`);
  return (
    <figure className="prose-picture" style={{ width: `${width ?? 100}%`, maxWidth: mostWide(of) }}>
      <a href={file} target="_blank" rel="noreferrer" className="block" aria-label={t("write.picture.open", { name: alt || t("write.picture") })}>
        <img src={file} alt={alt} width={of.w} height={of.h} loading="lazy" data-src={src} data-width={width ?? undefined} />
      </a>
      {alt && <figcaption>{alt}</figcaption>}
    </figure>
  );
}

// wordsOf is what an item says, which is what its box is called.
const wordsOf = ([first]: Block[]): string => (first?.is === "text" ? first.runs.map((r) => r.text).join("").trim() : "");

// next counts the boxes of a text as they are drawn, so that each knows which one it is.
type Count = { next: number };

function Blocks({ blocks, count, onTick }: { blocks: Block[]; count: Count; onTick?: (n: number) => void }) {
  const { t } = useT();
  return blocks.map((b, i) => {
    switch (b.is) {
      case "text":
        return <p key={i}>{b.runs.length ? <Words runs={b.runs} /> : <br />}</p>;
      case "heading": {
        // The page has h1 and h2 of its own.
        const H = `h${Math.min(3, b.level) + 2}` as "h3" | "h4" | "h5";
        return (
          <H key={i} data-level={b.level}>
            <Words runs={b.runs} />
          </H>
        );
      }
      case "quote":
        return (
          <blockquote key={i}>
            <Blocks blocks={b.blocks} count={count} onTick={onTick} />
          </blockquote>
        );
      case "callout":
        return (
          <div key={i} className="callout" data-kind={b.kind} role="note" aria-label={t(`write.callout.${b.kind}`)}>
            <div className="callout-body">
              <Blocks blocks={b.blocks} count={count} onTick={onTick} />
            </div>
          </div>
        );
      case "code":
        return <CodeBlock key={i} text={b.text} lines lang={b.lang} plain={!colours(b.lang)} />;
      case "list": {
        const items = b.items.map((it, k) => {
          const inner = (n: Count) => <Blocks blocks={it.blocks} count={n} onTick={onTick} />;
          if (it.checked === null) return <li key={k}>{inner(count)}</li>;
          const n = count.next++;
          return (
            <li key={k} data-checked={it.checked}>
              <input type="checkbox" className="check" checked={it.checked} disabled={!onTick} onChange={() => onTick?.(n)} aria-label={wordsOf(it.blocks) || t("write.tick", { n: n + 1 })} />
              <div className="prose-item">{inner(count)}</div>
            </li>
          );
        });
        return b.ordered ? (
          <ol key={i} start={b.start === 1 ? undefined : b.start}>
            {items}
          </ol>
        ) : (
          <ul key={i}>{items}</ul>
        );
      }
      case "table": {
        const side = (k: number) => (b.align[k] ? { textAlign: b.align[k] } : undefined);
        return (
          <div key={i} className="prose-table">
            <table>
              {b.head.some((c) => c.length > 0) && (
                <thead>
                  <tr>
                    {b.head.map((c, k) => (
                      <th key={k} style={side(k)}>
                        <Words runs={c} />
                      </th>
                    ))}
                  </tr>
                </thead>
              )}
              <tbody>
                {b.rows.map((r, n) => (
                  <tr key={n}>
                    {r.map((c, k) => (
                      <td key={k} style={side(k)}>
                        <Words runs={c} />
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        );
      }
      case "picture":
        return <Picture key={i} src={b.src} alt={b.alt} width={b.width} />;
      case "rule":
        return <hr key={i} />;
    }
  });
}

// Prose draws a text. onChange is for somebody who may write in it: its boxes are ticked where they stand, and the text that
// this makes of it is what is stored.
export const Prose = memo(function Prose({ text, onChange, className = "" }: { text: string; onChange?: (text: string) => void; className?: string }) {
  const blocks = useMemo(() => read(text), [text]);
  return (
    <div className={`prose ${className}`}>
      <Blocks blocks={blocks} count={{ next: 0 }} onTick={onChange && ((n) => onChange(ticked(text, n)))} />
    </div>
  );
});
