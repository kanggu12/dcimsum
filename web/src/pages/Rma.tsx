// RMA: the parts and devices that go back to their maker, the list at /rma and one of them at /rma/:id.
import { useParams } from "react-router";
import type { S } from "../api/client";
import { idOf } from "../lib/route";
import { Gone, RmaPage } from "./rma/Page";
import { RmaList } from "./rma/List";

export default function Rma({ me }: { me: S["Me"] }) {
  const { id } = useParams();
  if (!id) return <RmaList me={me} />;
  const n = idOf(id);
  return n ? <RmaPage key={n} id={n} me={me} /> : <Gone />;
}
