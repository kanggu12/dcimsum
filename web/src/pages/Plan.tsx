// The floor plan: /plan lists the server rooms, /plan/:room is the plan of one.
import { useParams } from "react-router";
import type { S } from "../api/client";
import { Editor } from "./plan/Editor";
import { Rooms } from "./plan/Rooms";

export default function Plan({ me }: { me: S["Me"] }) {
  const { room } = useParams();
  // A new room starts a new editor: its view, picks and moves belong to the room.
  return room ? <Editor key={room} me={me} roomId={Number(room)} /> : <Rooms me={me} />;
}
