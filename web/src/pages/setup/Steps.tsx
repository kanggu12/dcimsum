// The steps after the server's own setup, each in the card of the wizard (pages/Start.tsx). They come later than the page they
// stand on: whoever only signs in has no use for them.
import { CollectStep } from "./CollectStep";
import { FindStep } from "./FindStep";
import { PowerStep } from "./PowerStep";
import { ReadyStep } from "./ReadyStep";
import { move, type Stand } from "./rest";
import { RoomStep } from "./RoomStep";

export default function Steps({ stand, open }: { stand: Stand; open: (to: string) => void }) {
  // Each says which step it is of: a save may end when another one is open.
  const from = stand.step;
  const [next, over, back] = [() => move("on", from), () => move("over", from), () => move("back", from)];
  if (stand.step === "room") return <RoomStep done={stand.far !== "room" && !stand.passed.includes("room")} next={next} over={over} back={back} />;
  if (stand.step === "power") return <PowerStep next={next} over={over} back={back} />;
  if (stand.step === "collect") return <CollectStep next={next} over={over} back={back} />;
  if (stand.step === "find") return <FindStep next={next} over={over} back={back} />;
  return <ReadyStep begun={stand.begun} open={open} back={back} />;
}
