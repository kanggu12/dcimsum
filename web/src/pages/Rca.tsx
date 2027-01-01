// Root cause analysis: the reports at /rca, what they have to be done at /rca/actions, what they come to at /rca/analysis,
// and one of them at /rca/:id.
import { useParams } from "react-router";
import type { S } from "../api/client";
import { idOf } from "../lib/route";
import { RcaActions } from "./rca/Actions";
import { RcaAnalysis } from "./rca/Analysis";
import { RcaList } from "./rca/List";
import { Gone, RcaPage } from "./rca/Page";

export default function Rca({ me }: { me: S["Me"] }) {
  const { part } = useParams();
  if (!part) return <RcaList me={me} />;
  if (part === "actions") return <RcaActions me={me} />;
  if (part === "analysis") return <RcaAnalysis />;
  const id = idOf(part);
  return id ? <RcaPage key={id} id={id} me={me} /> : <Gone />;
}
