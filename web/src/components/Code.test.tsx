import { renderToStaticMarkup } from "react-dom/server";
import { beforeAll, describe, expect, it } from "vitest";
import { loadWords, translate } from "../i18n";
import { withCode } from "./Code";

const html = (text: string) => renderToStaticMarkup(<>{withCode(text)}</>);

describe("withCode", () => {
  beforeAll(async () => void (await loadWords("en")));
  it("sets what stands between two backticks", () => {
    expect(html("Set `--public-url` in `dcimsum serve`.")).toBe('Set <code class="code whitespace-nowrap"><span class="tok tok-flag">--public-url</span></code> in <code class="code"><span class="tok tok-prog">dcimsum</span> <span class="tok tok-sub">serve</span></code>.');
    expect(html("5` 3")).toBe("5` 3");
  });
  it("leaves the backticks of a name to the name", () => {
    expect(html(translate("en", "access.try.ok.sudo", { name: "web`01", ms: 210 }))).toBe('Signed in to web`01, and <code class="code"><span class="tok tok-prog">sudo</span></code> works (210 ms).');
    expect(html(translate("en", "action.copy_what", { what: "bmc `lab` old" }))).toBe("Copy bmc `lab` old");
  });
});
