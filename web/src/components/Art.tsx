// What a list is about, as a composition of a few flat shapes: what an empty list shows in place of
// its rows. They are made as the mark is (Logo.tsx): bars and discs in the ink, one piece in ice
// blue that is set down as the picture comes, and here and there a dot thrown off to a side.
import type { ReactNode } from "react";

export type Subject = "racks" | "devices" | "cables" | "calm" | "search" | "work" | "spares" | "addresses" | "keys" | "way" | "people" | "photos" | "power" | "plan" | "readings" | "log" | "file" | "labels" | "compare" | "clusters" | "console" | "message" | "same" | "model" | "gone" | "sheet" | "out" | "returns" | "leaving";

// Each in a box of 64 by 64. The ink is currentColor; `ice` is the blue piece, and `far` what stands back.
const ice = (piece: ReactNode, from: "top" | "left" | "right" = "top") => (
  <g className={`art-ice art-${from}`} fill="var(--brand)">
    {piece}
  </g>
);
const far = (piece: ReactNode) => <g opacity="0.42">{piece}</g>;

const pictures: Record<Subject, () => ReactNode> = {
  // A frame with two units in it, and one on its way in.
  racks: () => (
    <>
      <path d="M10 6h36v52h-36ZM15 11h26v42h-26Z" fillRule="evenodd" />
      <path d="M18 36h20v6h-20ZM18 44h20v6h-20Z" />
      {ice(<path d="M27 21h31v9h-31ZM51 24h3v3h-3Z" fillRule="evenodd" />, "right")}
    </>
  ),
  // Machines on a shelf, the newest set down on top.
  devices: () => (
    <>
      <path d="M8 32h48v10h-48ZM39 35.5h4v3h-4ZM46 35.5h4v3h-4Z" fillRule="evenodd" />
      {far(<path d="M8 45h48v10h-48Z" />)}
      {ice(<path d="M14 16h42v13h-42ZM39 21h4v3h-4ZM46 21h4v3h-4Z" fillRule="evenodd" />)}
    </>
  ),
  // Two plugs that face each other across a gap.
  cables: () => (
    <>
      <path d="M2 47h9a7 7 0 0 0 7-7v-1h-7v-14h14v3h6v8h-6v3h-2v1a12 12 0 0 1-12 12h-9Z" />
      {ice(<path d="M62 17h-9a7 7 0 0 0-7 7v1h7v14h-14v-3h-6v-8h6v-3h2v-1a12 12 0 0 1 12-12h9Z" />, "right")}
    </>
  ),
  // Evening over flat water: nothing is wrong.
  calm: () => (
    <>
      {ice(<path d="M16 36a16 16 0 0 1 32 0Z" />)}
      <path d="M6 39h52v5h-52Z" />
      {far(<path d="M14 47h36v4h-36ZM23 54h18v3h-18Z" />)}
    </>
  ),
  // A glass with nothing under it but a dot.
  search: () => (
    <>
      <path d="M27 7a20 20 0 1 1 0 40a20 20 0 1 1 0-40ZM27 13a14 14 0 1 0 0 28a14 14 0 1 0 0-28Z" fillRule="evenodd" />
      {ice(<path d="M43.5 39.3l15 15l-5 5l-15-15Z" />, "right")}
      {far(<circle cx="27" cy="27" r="3" />)}
    </>
  ),
  // Three steps, the first one done.
  work: () => (
    <>
      <path d="M27 12h29v6h-29Z" />
      <path d="M8 27h12v12h-12ZM11 30v6h6v-6Z" fillRule="evenodd" />
      <path d="M27 30h29v6h-29Z" />
      {far(<path d="M8 45h12v12h-12ZM11 48v6h6v-6ZM27 48h18v6h-18Z" fillRule="evenodd" />)}
      {ice(<path d="M8 9h12v12h-12Z" />)}
    </>
  ),
  // Trays, one with a part in it.
  spares: () => (
    <>
      <path d="M6 10h4v16h16v-16h4v20h-24ZM34 10h4v16h16v-16h4v20h-24Z" />
      {far(<path d="M6 34h4v16h16v-16h4v20h-24ZM34 34h4v16h16v-16h4v20h-24Z" />)}
      {ice(<path d="M41 13h10v10h-10Z" />)}
    </>
  ),
  // The addresses of a network, one of them taken.
  addresses: () => (
    <>
      {far(<path d="M8 8h10v10h-10ZM34 8h10v10h-10ZM47 8h9v10h-9ZM8 21h10v10h-10ZM21 34h10v10h-10ZM47 21h9v10h-9ZM34 47h10v9h-10ZM47 47h9v9h-9ZM8 47h10v9h-10Z" />)}
      <path d="M21 8h10v10h-10ZM21 21h10v10h-10ZM8 34h10v10h-10ZM34 34h10v10h-10ZM47 34h9v10h-9ZM21 47h10v9h-10Z" />
      {ice(<path d="M34 21h10v10h-10Z" />)}
    </>
  ),
  // A key: a ring in the ink, and its shaft.
  keys: () => (
    <>
      <path d="M20 16a15 15 0 1 1 0 30a15 15 0 1 1 0-30ZM20 23a8 8 0 1 0 0 16a8 8 0 1 0 0-16Z" fillRule="evenodd" />
      {ice(<path d="M36 28h24v16h-6v-10h-5v7h-6v-7h-7Z" />, "right")}
    </>
  ),
  // Stops on the way to a machine.
  way: () => (
    <>
      <path d="M4 29h10v6h-10ZM22 29h10v6h-10Z" />
      <circle cx="18" cy="32" r="8" />
      {far(<path d="M32 29h6v6h-6Z" />)}
      {ice(<path d="M38 20h22v24h-22ZM43 26h12v3h-12ZM43 33h12v3h-12Z" fillRule="evenodd" />, "right")}
    </>
  ),
  people: () => (
    <>
      {far(
        <>
          <circle cx="45" cy="25" r="7" />
          <path d="M32 52a14 14 0 0 1 28 0Z" />
        </>,
      )}
      <circle cx="24" cy="19" r="9" />
      {ice(<path d="M5 52a19 19 0 0 1 38 0Z" />)}
    </>
  ),
  // A picture: a hill and a sun.
  photos: () => (
    <>
      <path d="M5 11h54v42h-54ZM10 16v32h44v-32Z" fillRule="evenodd" />
      <path d="M13 45a13 13 0 0 1 26 0Z" />
      {ice(<circle cx="43" cy="26" r="6" />)}
    </>
  ),
  // A plug, its pins up.
  power: () => (
    <>
      <path d="M19 6h7v15h-7ZM38 6h7v15h-7Z" />
      {ice(<path d="M10 24h44a22 22 0 0 1-44 0Z" />)}
      {far(<path d="M29 49h6v11h-6Z" />)}
    </>
  ),
  // A room with its door open, and a row in it.
  plan: () => (
    <>
      <path d="M6 8h52v48h-20v-5h15v-38h-42v38h7v5h-12Z" />
      {far(<path d="M18 56v-18a18 18 0 0 1 18 18h-4a14 14 0 0 0-10-13.4v13.4Z" />)}
      {ice(<path d="M18 20h28v10h-28Z" />)}
    </>
  ),
  // Columns, the last of them the highest.
  readings: () => (
    <>
      {far(<path d="M6 40h10v14h-10Z" />)}
      <path d="M20 28h10v26h-10ZM34 34h10v20h-10Z" />
      {ice(<path d="M48 12h10v42h-10Z" />)}
    </>
  ),
  // What happened, the newest first.
  log: () => (
    <>
      {far(<path d="M12 24h4v3h-4ZM12 41h4v5h-4Z" />)}
      <circle cx="14" cy="34" r="6" />
      <path d="M27 11h31v6h-31ZM27 31h22v6h-22Z" />
      {far(<path d="M14 47a5 5 0 1 1 0 10a5 5 0 1 1 0-10ZM27 49h27v6h-27Z" />)}
      {ice(<circle cx="14" cy="14" r="8" />)}
    </>
  ),
  // Something that comes into a tray.
  file: () => (
    <>
      <path d="M6 36h7v14h38v-14h7v21h-52Z" />
      {ice(<path d="M27 6h10v18h11l-16 18l-16-18h11Z" />)}
    </>
  ),
  labels: () => (
    <>
      {far(<path d="M16 41h42v14h-42Z" />)}
      {ice(<path d="M6 12h38l14 13l-14 13h-38ZM42 21.5a3.5 3.5 0 1 0 0 7a3.5 3.5 0 1 0 0-7ZM12 21h18v3h-18ZM12 27h12v3h-12Z" fillRule="evenodd" />, "left")}
    </>
  ),
  // Two columns, unlike in one place.
  compare: () => (
    <>
      <path d="M8 8h21v12h-21ZM8 24h21v12h-21ZM8 40h21v16h-21ZM35 8h21v12h-21ZM35 40h21v16h-21Z" />
      {ice(<path d="M39 24h21v12h-21Z" />, "right")}
    </>
  ),
  // Nodes that belong together.
  clusters: () => (
    <>
      {far(<path d="M14.2 20.7l25-9l1.6 4.7l-25 9ZM37.6 14.7l4.8-1.4l11 37l-4.8 1.4ZM12.5 32h5v10h-5ZM24 48.5h18v5h-18Z" />)}
      <path d="M6 14h18v18h-18ZM6 42h18v18h-18Z" />
      <path d="M42 42h18v18h-18Z" />
      {ice(<path d="M30 4h20v20h-20Z" />)}
    </>
  ),
  console: () => (
    <>
      <path d="M5 10h54v44h-54ZM10 15v34h44v-34Z" fillRule="evenodd" />
      {ice(<path d="M16 21l4.5-3l13 14l-13 14l-4.5-3l10-11Z" />, "left")}
      <path d="M35 40h13v5h-13Z" />
    </>
  ),
  // A letter, its flap down.
  message: () => (
    <>
      <path d="M5 20l27 20l27-20v34h-54Z" />
      {ice(<path d="M5 10h54v3l-27 20l-27-20Z" />)}
    </>
  ),
  // Two that lie on one another: what is recorded is what is there.
  same: () => (
    <>
      <path d="M8 20h36v36h-36ZM14 26v24h24v-24Z" fillRule="evenodd" />
      {ice(<path d="M20 8h36v36h-9v-27h-27Z" />, "right")}
    </>
  ),
  // The front of a machine.
  model: () => (
    <>
      <path d="M4 20h56v24h-56ZM9 25h7v14h-7ZM19 25h7v14h-7ZM29 25h7v14h-7Z" fillRule="evenodd" />
      {ice(<circle cx="50" cy="32" r="6" />)}
      {far(<path d="M4 48h56v4h-56Z" />)}
    </>
  ),
  // Rows and columns, with one row that is read.
  sheet: () => (
    <>
      <path d="M6 9h52v11h-52Z" />
      {far(<path d="M6 23h14v8h-14ZM23 23h35v8h-35ZM6 45h14v9h-14ZM23 45h35v9h-35Z" />)}
      {ice(<path d="M6 34h52v8h-52Z" />, "left")}
    </>
  ),
  // Something that leaves the tray.
  out: () => (
    <>
      <path d="M6 36h7v14h38v-14h7v21h-52Z" />
      {ice(<path d="M27 42h10v-18h11l-16-18l-16 18h11Z" />)}
    </>
  ),
  // A frame that stands empty, and its unit on the floor beside it.
  // A box that goes out one way while another comes the other.
  returns: () => (
    <>
      <path d="M8 34h26v24h-26ZM18 34v8h6v-8Z" fillRule="evenodd" />
      {ice(<path d="M32 8h24v22h-24ZM41 8v7h6v-7Z" fillRule="evenodd" />, "right")}
      {far(<path d="M10 22h10v-6l10 8l-10 8v-6h-10ZM54 46h-8v-6l-8 8l8 8v-6h8Z" />)}
    </>
  ),
  // A machine on its way out of the frame that it stood in.
  leaving: () => (
    <>
      <path d="M8 6h30v52h-30ZM13 11h20v42h-20Z" fillRule="evenodd" />
      {far(<path d="M15 16h16v5h-16ZM15 24h16v5h-16Z" />)}
      {ice(<path d="M24 36h34v11h-34ZM51 40h3v3h-3Z" fillRule="evenodd" />, "left")}
    </>
  ),
  gone: () => (
    <>
      <path d="M6 6h32v52h-32ZM11 11v42h22v-42Z" fillRule="evenodd" />
      {far(<path d="M14 20h16v4h-16ZM14 30h16v4h-16ZM14 40h16v4h-16Z" />)}
      {ice(<path d="M40.4 53.5l18-13l5.6 7.5l-14.5 10.5h-5.5Z" />, "right")}
    </>
  ),
};

export function Art({ of, size = 56 }: { of: Subject; size?: number }) {
  return (
    <svg data-drawing data-art={of} width={size} height={size} viewBox="0 0 64 64" fill="currentColor" aria-hidden="true" className="art flex-none">
      {pictures[of]()}
    </svg>
  );
}
