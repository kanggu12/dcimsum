// The floor plan: /plan lists the server rooms, /plan/:room is the plan of one.
import { ChevronLeft } from "lucide-react";
import { Link, useParams } from "react-router";
import type { S } from "../api/client";
import { ErrorNote } from "../components/Bits";
import { useT } from "../i18n";
import { idOf, notThere } from "../lib/route";
import { Editor } from "./plan/Editor";
import { Rooms } from "./plan/Rooms";

export default function Plan({ me }: { me: S["Me"] }) {
  const { room } = useParams();
  if (!room) return <Rooms me={me} />;
  const id = idOf(room);
  // An address whose id is not one (/plan/abc) is a room that is not there, said as the plan
  // says it of a room that is not stored.
  if (!id) return <NoRoom />;
  // A new room starts a new editor: its view, picks and moves belong to the room, and what is
  // drawn to the person, who may change in an open tab by signing in from another one.
  return <Editor key={`${me.user.id}.${room}`} me={me} roomId={id} />;
}

function NoRoom() {
  const { t } = useT();
  return (
    <div className="pt-6">
      <ErrorNote error={notThere} />
      <Link to="/plan" className="btn mt-4">
        <ChevronLeft size={14} /> {t("plan.rooms.back")}
      </Link>
    </div>
  );
}
