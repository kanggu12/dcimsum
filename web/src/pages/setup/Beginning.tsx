// The three ways to begin, drawn in lines: a room with its rows of racks and its lengths, a list whose lines become devices, and
// a rack that is full already. In the ink of the words beside them, with the one accent where the eye is to go.
const line = { fill: "none", stroke: "currentColor", strokeWidth: 1.25 } as const;
const lit = { ...line, stroke: "var(--accent)" } as const;

export function Beginning({ of }: { of: "new" | "file" | "example" }) {
  return (
    <svg viewBox="0 0 168 104" className="block h-full max-h-[104px] w-full" aria-hidden="true">
      {of === "new" && <Room />}
      {of === "file" && <List />}
      {of === "example" && <Full />}
    </svg>
  );
}

// A row is six cabinets, their fronts to the aisle between the two rows.
function Room() {
  const row = (y: number, front: number) => (
    <>
      {[0, 1, 2, 3, 4, 5].map((i) => (
        <rect key={i} x={42.5 + i * 13} y={y} width={13} height={22} style={line} />
      ))}
      <path d={`M42.5 ${front}h78`} style={{ ...lit, strokeWidth: 2.5 }} />
    </>
  );
  return (
    <>
      <rect x={22.5} y={2.5} width={118} height={84} style={line} />
      <rect x={26.5} y={6.5} width={110} height={76} style={{ ...line, opacity: 0.55 }} />
      {row(14.5, 36.5)}
      {row(52.5, 52.5)}
      {/* Its width along the foot, and its depth up the right. */}
      <path d="M22.5 96.5h118M20 99l5-5M138 99l5-5M150.5 2.5v84M148 0l5 5M148 84l5 5" style={{ ...line, opacity: 0.7 }} />
    </>
  );
}

function List() {
  return (
    <>
      <path d="M14.5 6.5h52l12 12v78h-64z" style={line} />
      <path d="M66.5 6.5v12h12" style={line} />
      {[34.5, 48.5, 62.5, 76.5].map((y) => (
        <path key={y} d={`M24.5 ${y}h14M44.5 ${y}h24`} style={{ ...line, opacity: 0.7 }} />
      ))}
      <path d="M88.5 52.5h18M101.5 46.5l6 6-6 6" style={lit} />
      {[22.5, 42.5, 62.5].map((y) => (
        <g key={y}>
          <rect x={116.5} y={y} width={40} height={16} style={line} />
          <path d={`M122.5 ${y + 8}h12`} style={{ ...line, opacity: 0.7 }} />
          <circle cx={149.5} cy={y + 8} r={1.75} style={{ fill: "var(--accent)" }} />
        </g>
      ))}
    </>
  );
}

function Full() {
  const rack = (x: number, tall: number[]) => {
    let y = 8.5;
    return (
      <g key={x}>
        <rect x={x} y={4.5} width={40} height={94} style={line} />
        {tall.map((h, i) => {
          const top = y;
          y += h + 2;
          return (
            <g key={i}>
              <rect x={x + 4} y={top} width={32} height={h} style={{ ...line, opacity: 0.75 }} />
              <circle cx={x + 31} cy={top + h / 2} r={1.5} style={{ fill: "var(--accent)" }} />
            </g>
          );
        })}
      </g>
    );
  };
  return (
    <>
      {rack(16.5, [8, 8, 18, 18, 8, 14])}
      {rack(64.5, [18, 8, 8, 8, 18, 14])}
      {rack(112.5, [8, 14, 14, 18, 8, 12])}
    </>
  );
}
