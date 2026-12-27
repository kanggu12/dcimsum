import { describe, expect, it } from "vitest";
import { coloured, inWords, shell } from "./shell";

const said = (text: string) => coloured(text).filter((t) => t.kind && t.text.trim()).map((t) => `${t.kind}:${t.text}`);

describe("the colours of a command", () => {
  it("tells the program, what it is to do, its options and what they are set to", () => {
    expect(said("dcimsum admin reset-password kim")).toEqual(["prog:dcimsum", "sub:admin", "sub:reset-password", "sub:kim"].slice(0, 4));
    expect(said("docker run -d -p 8740:8740 \\\n  -v dcimsum-data:/data \\\n  ghcr.io/kanggu12/dcimsum:latest")).toEqual(["prog:docker", "sub:run", "flag:-d", "flag:-p", "op:\\", "flag:-v", "op:\\"]);
    expect(said('curl -H "Authorization: Bearer <token>" https://dcim.example.com/api/v1/devices')).toEqual(["prog:curl", "flag:-H", 'str:"Authorization: Bearer ', "own:<token>", 'str:"', "url:https://dcim.example.com/api/v1/devices"]);
    expect(said("helm install dcimsum oci://x --set gateway.enabled=true --version=0.14.0")).toEqual(["prog:helm", "sub:install", "sub:dcimsum", "flag:--set", "flag:--version", "op:=", "str:0.14.0"]);
  });
  it("begins again after another command, on another line, and behind sudo", () => {
    expect(said("curl -fsSL x | sh\nsudo systemctl status dcimsum # looks")).toEqual(["prog:curl", "flag:-fsSL", "op:|", "prog:sh", "prog:sudo", "prog:systemctl", "sub:status", "sub:dcimsum", "note:# looks"]);
    expect(said("TOKEN=abc dcimsum mcp")).toEqual(["var:TOKEN", "op:=", "str:abc", "prog:dcimsum", "sub:mcp"]);
  });
  it("loses nothing of the text", () => {
    for (const text of ["a  'b c'  \"d\" $HOME ${X:-y} $(cat f) # e", "x\\\n  --y=<z>\n\n", '{"a": [1, true, "b"], "c": {"d": null}}', "a: 1\nb:\n  - c # d\n", "Authorization: Bearer <token>", "it's", 'say "', "", "100% ; <"])
      expect(coloured(text).map((t) => t.text).join("")).toBe(text);
  });
  it("reads JSON, YAML and a header", () => {
    expect(said('{"url": "https://x/mcp", "n": 3}')).toEqual(["op:{", 'key:"url"', "op::", 'str:"', "url:https://x/mcp", 'str:"', "op:,", 'key:"n"', "op::", "num:3", "op:}"]);
    expect(said("services:\n  dcimsum:\n    image: x # y")).toEqual(["key:services", "op::", "key:dcimsum", "op::", "key:image", "op::", "str: x", "note: # y"]);
    expect(said("Authorization: Bearer <token>")).toEqual(["key:Authorization", "op:: ", "prog:Bearer", "own:<token>"]);
  });
  it("reads an address with its header, a name that is given, and a place for one's own in any language", () => {
    expect(said("https://x/mcp\nAuthorization: Bearer $T")).toEqual(["url:https://x/mcp", "key:Authorization", "op:: ", "prog:Bearer", "var:$T"]);
    expect(said("docker run --name dcimsum-gateway x")).toEqual(["prog:docker", "sub:run", "flag:--name"]);
    expect(said("dcimsum admin reset-password <사용자>")).toEqual(["prog:dcimsum", "sub:admin", "sub:reset-password", "own:<사용자>"]);
  });
  it("leaves the names in a sentence as they are", () => {
    expect(inWords("setup-code")).toEqual([{ text: "setup-code", kind: "" }]);
    expect(inWords("--public-url")).toEqual([{ text: "--public-url", kind: "flag" }]);
    expect(inWords("dcimsum restore")[0]).toEqual({ text: "dcimsum", kind: "prog" });
    expect(inWords("dcimsum restore").map((t) => t.text).join("")).toBe("dcimsum restore");
    expect(shell("")).toEqual([]);
  });
});
