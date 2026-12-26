// Work orders: the list at /work, one work order at /work/:id, and its steps one at a time for a
// phone at /work/:id/steps.
import { useParams } from "react-router";
import type { S } from "../api/client";
import { idOf } from "../lib/route";
import { WorkList } from "./work/List";
import { Gone, OrderPage } from "./work/Order";
import { Through } from "./work/Through";

export default function Work({ me, steps }: { me: S["Me"]; steps?: boolean }) {
  const { id } = useParams();
  const n = idOf(id);
  if (!id) return <WorkList me={me} />;
  // An address whose id is not one is of a work order that is not there.
  if (!n) return <Gone />;
  // The key starts each work order's page afresh: its open sheets are its own.
  return steps ? <Through key={n} id={n} me={me} /> : <OrderPage key={n} id={n} me={me} />;
}
