// Top-down dish illustrations, drawn in SVG (no stock photos, no emoji).
// Each dish is a group centred at 0,0, about 130 units across, lit from the
// top-left with one flat shadow to the bottom-right.

import type { ReactNode } from "react";

export type DishKind = "pizza" | "dosa" | "biryani" | "noodles" | "momos" | "kebab" | "chaat" | "bowl" | "coffee" | "thali";

export const DISH_KINDS: { kind: DishKind; label: string }[] = [
  { kind: "thali", label: "Thali / North Indian" },
  { kind: "biryani", label: "Biryani" },
  { kind: "dosa", label: "Dosa / South Indian" },
  { kind: "pizza", label: "Pizza / Italian" },
  { kind: "noodles", label: "Noodles / Chinese" },
  { kind: "momos", label: "Momos / Tibetan" },
  { kind: "kebab", label: "Kebabs / Tandoor" },
  { kind: "chaat", label: "Chaat / Street food" },
  { kind: "bowl", label: "Salads & bowls" },
  { kind: "coffee", label: "Café & desserts" },
];

/** The colour field each dish sits on. */
const FIELD: Record<DishKind, string> = {
  pizza: "#ffcf3f",
  dosa: "#ffb23a",
  biryani: "#f7d9a8",
  noodles: "#ff8a5b",
  momos: "#ffd9c2",
  kebab: "#ffc93c",
  chaat: "#ffe27a",
  bowl: "#bfe3a5",
  coffee: "#f1dcc2",
  thali: "#ffd24d",
};

/** Guess a dish from a restaurant's cuisine and name (older data has none). */
export function dishKind(r: { cuisine?: string; name?: string; art?: { kind?: string } }): DishKind {
  if (r.art?.kind && r.art.kind in FIELD) return r.art.kind as DishKind;
  const t = `${r.cuisine ?? ""} ${r.name ?? ""}`.toLowerCase();
  const rules: [RegExp, DishKind][] = [
    [/momo|tibet/, "momos"],
    [/pizza|italian|pasta/, "pizza"],
    [/dosa|idli|south indian|udupi/, "dosa"],
    [/biryani|hyderabad|mughlai/, "biryani"],
    [/chinese|noodle|wok|asian|thai/, "noodles"],
    [/kebab|tandoor|grill|bbq/, "kebab"],
    [/chaat|street|snack/, "chaat"],
    [/salad|bowl|healthy|vegan/, "bowl"],
    [/caf[eé]|coffee|dessert|bake|tea/, "coffee"],
  ];
  return rules.find(([re]) => re.test(t))?.[1] ?? "thali";
}

const shadow = (r: number) => <circle cx={7} cy={9} r={r} fill="rgba(60,20,10,.18)" />;

function Plate(props: { r?: number; steel?: boolean; children: ReactNode }) {
  const r = props.r ?? 62;
  return (
    <g>
      {shadow(r)}
      <circle r={r} fill={props.steel ? "#d7dbe0" : "#fffdf8"} />
      <circle r={r - 8} fill={props.steel ? "#c4c9cf" : "#f3ece0"} />
      <path d={`M${-r + 6} -8 A${r - 6} ${r - 6} 0 0 1 -8 ${-r + 6}`} stroke="#fff" strokeWidth={3} fill="none" opacity={0.8} />
      {props.children}
    </g>
  );
}

function Bowl(props: { r: number; x?: number; y?: number; fill: string; rim?: string; children?: ReactNode }) {
  return (
    <g transform={`translate(${props.x ?? 0} ${props.y ?? 0})`}>
      <circle cx={3} cy={4} r={props.r} fill="rgba(60,20,10,.16)" />
      <circle r={props.r} fill={props.rim ?? "#fffdf8"} />
      <circle r={props.r - 3.5} fill={props.fill} />
      {props.children}
    </g>
  );
}

const pizza = (
  <g>
    {shadow(58)}
    <circle r={58} fill="#e2a14a" />
    <circle r={50} fill="#d9412b" />
    {[[-18, -20, 15], [14, -24, 12], [24, 8, 16], [-6, 18, 14], [-28, 10, 11], [6, -2, 10]].map(([x, y, r], i) => (
      <circle key={i} cx={x} cy={y} r={r} fill="#ffd25a" />
    ))}
    {[[-22, -6], [10, -32], [30, -10], [12, 26], [-18, 30], [-34, -22], [24, 28]].map(([x, y], i) => (
      <g key={i}>
        <circle cx={x} cy={y} r={6.5} fill="#a3171a" />
        <circle cx={x! - 1.5} cy={y! - 1.5} r={2} fill="#d8402f" />
      </g>
    ))}
    {[[2, 10, 30], [-30, -4, -40], [28, -26, 70]].map(([x, y, a], i) => (
      <ellipse key={i} cx={x} cy={y} rx={7} ry={3.5} fill="#3e8e3a" transform={`rotate(${a} ${x} ${y})`} />
    ))}
    {[0, 60, 120].map((a) => (
      <line key={a} x1={-58} y1={0} x2={58} y2={0} stroke="#e2a14a" strokeWidth={2} transform={`rotate(${a})`} opacity={0.7} />
    ))}
  </g>
);

const dosa = (
  <g>
    <g transform="rotate(-18)">
      <ellipse cx={6} cy={8} rx={78} ry={44} fill="rgba(60,20,10,.16)" />
      <ellipse rx={78} ry={44} fill="#3f9a45" />
      <path d="M-76 0 L76 0" stroke="#7cc46b" strokeWidth={3} />
      {[-50, -25, 0, 25, 50].map((x) => (
        <path key={x} d={`M${x} 0 L${x + 16} -36 M${x} 0 L${x + 16} 36`} stroke="#58b053" strokeWidth={1.5} />
      ))}
      <rect x={-70} y={-15} width={128} height={30} rx={15} fill="#e9a237" />
      <rect x={-70} y={-15} width={128} height={11} rx={6} fill="#f6c15a" />
      {[-48, -26, -4, 18, 40].map((x) => (
        <path key={x} d={`M${x} -13 q4 13 0 26`} stroke="#b9741f" strokeWidth={2} fill="none" />
      ))}
    </g>
    <Bowl r={15} x={-38} y={36} fill="#f2efe0">
      <circle cx={-4} cy={-3} r={3} fill="#9ccf6e" />
    </Bowl>
    <Bowl r={16} x={-2} y={48} fill="#e06d2a">
      <circle cx={4} cy={-4} r={3} fill="#f6b04a" />
      <circle cx={-5} cy={3} r={2.5} fill="#3e8e3a" />
    </Bowl>
  </g>
);

const biryani = (
  <g>
    {shadow(60)}
    <circle r={60} fill="#b8862a" />
    <circle r={54} fill="#d6a640" />
    <circle r={48} fill="#f6e2b3" />
    {[[-14, -16, 18], [18, 10, 15], [-20, 20, 12], [22, -22, 10]].map(([x, y, r], i) => (
      <circle key={i} cx={x} cy={y} r={r} fill="#f3a93a" opacity={0.75} />
    ))}
    {Array.from({ length: 46 }, (_, i) => {
      const a = i * 2.4, d = 8 + ((i * 37) % 38);
      return <rect key={i} x={Math.cos(a) * d} y={Math.sin(a) * d} width={6} height={2} rx={1} fill="#fff8e6" transform={`rotate(${i * 47} ${Math.cos(a) * d} ${Math.sin(a) * d})`} />;
    })}
    <g transform="translate(14 -6)">
      <ellipse rx={14} ry={11} fill="#fffdf6" />
      <circle cx={1} cy={1} r={6} fill="#f5b225" />
    </g>
    {[[-26, -2], [-6, 28], [30, 22]].map(([x, y], i) => (
      <path key={i} d={`M${x} ${y} q6 -6 12 0`} stroke="#7a3d12" strokeWidth={3} fill="none" strokeLinecap="round" />
    ))}
    {[[-10, -32], [26, 32]].map(([x, y], i) => (
      <ellipse key={i} cx={x} cy={y} rx={6} ry={3} fill="#2f8a3c" transform={`rotate(${i * 50 - 20} ${x} ${y})`} />
    ))}
  </g>
);

const noodles = (
  <g>
    {shadow(58)}
    <circle r={58} fill="#c8231d" />
    <circle r={52} fill="#fffdf8" />
    <circle r={46} fill="#f4d9a0" />
    {Array.from({ length: 9 }, (_, i) => (
      <path
        key={i}
        d={`M-40 ${-30 + i * 7.5} q10 -9 20 0 t20 0 t20 0 t20 0`}
        stroke={i % 2 ? "#f0be55" : "#f6cf72"}
        strokeWidth={4}
        fill="none"
        strokeLinecap="round"
      />
    ))}
    {[[-20, -12, "#3e8e3a"], [16, 18, "#e3442c"], [24, -16, "#3e8e3a"], [-8, 24, "#f08a24"], [0, -4, "#e3442c"]].map(([x, y, c], i) => (
      <rect key={i} x={x as number} y={y as number} width={9} height={5} rx={2} fill={c as string} />
    ))}
    <rect x={-70} y={-48} width={130} height={5} rx={2.5} fill="#7a4a24" transform="rotate(14)" />
    <rect x={-70} y={-38} width={130} height={5} rx={2.5} fill="#8d5a2c" transform="rotate(14)" />
  </g>
);

const momos = (
  <g>
    {shadow(60)}
    <circle r={60} fill="#c9974f" />
    <circle r={52} fill="#dfb96f" />
    {Array.from({ length: 12 }, (_, i) => (
      <line key={i} x1={-52} y1={-44 + i * 8} x2={52} y2={-44 + i * 8} stroke="#c9974f" strokeWidth={1.2} />
    ))}
    {[[-18, -18], [18, -18], [-24, 14], [6, 10], [30, 18], [-4, 36]].map(([x, y], i) => (
      <g key={i} transform={`translate(${x} ${y})`}>
        <circle cx={2} cy={3} r={14} fill="rgba(60,20,10,.15)" />
        <circle r={14} fill="#fbf4e4" />
        <path d="M0 -12 q3 6 0 12 M-6 -9 q4 5 2 10 M6 -9 q-4 5 -2 10" stroke="#e2d4b6" strokeWidth={1.6} fill="none" />
        <circle r={3} fill="#efe3c8" />
      </g>
    ))}
    <Bowl r={15} x={44} y={-40} fill="#d93a22">
      <circle cx={-4} cy={-4} r={2.5} fill="#f47c4a" />
    </Bowl>
  </g>
);

const kebab = (
  <Plate>
    {[-14, 14].map((dy, k) => (
      <g key={k} transform={`translate(0 ${dy}) rotate(-24)`}>
        <rect x={-58} y={-1.5} width={116} height={3} fill="#8b5a2b" />
        {[-36, -14, 8, 30].map((x) => (
          <g key={x}>
            <rect x={x - 9} y={-8} width={18} height={16} rx={5} fill={k ? "#c9662f" : "#b4502a"} />
            <rect x={x - 6} y={-6} width={5} height={12} rx={2} fill="#7c2d14" opacity={0.6} />
          </g>
        ))}
      </g>
    ))}
    {[[-30, 34], [-14, 40]].map(([x, y], i) => (
      <circle key={i} cx={x} cy={y} r={8} fill="none" stroke="#e8a8c8" strokeWidth={3} />
    ))}
    <path d="M24 30 a14 14 0 0 1 20 10 z" fill="#f4e04d" stroke="#d3b52a" strokeWidth={1.5} />
  </Plate>
);

const chaat = (
  <Plate>
    {[[-22, -20], [6, -26], [28, -6], [-30, 8], [-6, 2], [18, 22], [-12, 30]].map(([x, y], i) => (
      <g key={i} transform={`translate(${x} ${y})`}>
        <circle cx={2} cy={2.5} r={11} fill="rgba(60,20,10,.15)" />
        <circle r={11} fill="#e8b35a" />
        <circle r={7} fill="#f4cf85" />
        <circle cx={-1} cy={-1} r={4} fill="#b9782c" />
      </g>
    ))}
    <Bowl r={16} x={40} y={30} fill="#8cc63f">
      <circle cx={-4} cy={-4} r={3} fill="#c5e27e" />
    </Bowl>
  </Plate>
);

const bowl = (
  <g>
    {shadow(58)}
    <circle r={58} fill="#fffdf8" />
    <circle r={50} fill="#e9f2d8" />
    {Array.from({ length: 16 }, (_, i) => {
      const a = (i * 137.5 * Math.PI) / 180, d = 12 + (i % 4) * 9;
      return (
        <ellipse key={i} cx={Math.cos(a) * d} cy={Math.sin(a) * d} rx={13} ry={7} fill={["#3e8e3a", "#5cad4a", "#7cc46b", "#2f7a34"][i % 4]} transform={`rotate(${i * 41} ${Math.cos(a) * d} ${Math.sin(a) * d})`} />
      );
    })}
    {[[-16, -10], [20, 14], [8, -26], [-24, 22]].map(([x, y], i) => (
      <g key={i}>
        <circle cx={x} cy={y} r={7} fill="#e3342a" />
        <circle cx={x! - 2} cy={y! - 2} r={2} fill="#ff8a7a" />
      </g>
    ))}
    <path d="M6 4 q14 -10 28 0 q-14 10 -28 0z" fill="#9bc85a" stroke="#4f7d27" strokeWidth={2} />
    {[[-4, 30], [2, 34], [-10, 34], [30, -12], [34, -6]].map(([x, y], i) => (
      <circle key={i} cx={x} cy={y} r={3.5} fill="#e6c98d" />
    ))}
  </g>
);

const coffee = (
  <g>
    <g transform="translate(-14 -6)">
      <circle cx={6} cy={8} r={46} fill="rgba(60,20,10,.16)" />
      <circle r={46} fill="#fffdf8" />
      <circle r={38} fill="#efe6d8" />
      <circle r={28} fill="#fffdf8" />
      <circle r={23} fill="#6b3a1f" />
      <path d="M0 10 C-14 0 -10 -14 0 -6 C10 -14 14 0 0 10z" fill="#ead2b0" />
      <rect x={26} y={-6} width={18} height={10} rx={5} fill="#fffdf8" />
    </g>
    <g transform="translate(40 34) rotate(-20)">
      <path d="M-32 6 C-24 -26 24 -26 32 6 C20 -6 -20 -6 -32 6z" fill="#d6852c" />
      <path d="M-20 -6 L-12 -20 M-4 -10 L0 -22 M10 -10 L12 -21" stroke="#a85a18" strokeWidth={2.5} strokeLinecap="round" />
    </g>
  </g>
);

const thali = (
  <Plate steel r={64}>
    <Bowl r={17} x={-28} y={-28} fill="#f2b632" rim="#d7dbe0" />
    <Bowl r={17} x={10} y={-36} fill="#c8371e" rim="#d7dbe0">
      <circle cx={-4} cy={-3} r={3} fill="#f08a5a" />
    </Bowl>
    <Bowl r={16} x={38} y={-10} fill="#5a9e3a" rim="#d7dbe0">
      <circle cx={-3} cy={-4} r={3} fill="#8cc63f" />
    </Bowl>
    <Bowl r={15} x={34} y={26} fill="#f7f4ea" rim="#d7dbe0">
      <circle cx={-3} cy={-2} r={2} fill="#7cc46b" />
    </Bowl>
    <circle cx={-14} cy={20} r={24} fill="#fbf6ea" />
    {Array.from({ length: 14 }, (_, i) => (
      <rect key={i} x={-28 + (i % 5) * 6} y={10 + Math.floor(i / 5) * 7} width={5} height={2} rx={1} fill="#efe6cf" />
    ))}
    <circle cx={4} cy={40} r={16} fill="#e3b36a" />
    <circle cx={8} cy={36} r={3} fill="#b87b33" />
  </Plate>
);

const DISH: Record<DishKind, ReactNode> = { pizza, dosa, biryani, noodles, momos, kebab, chaat, bowl, coffee, thali };

/** A dish on its colour field, filling the box (cropped, never squashed). */
export function DishArt(props: { kind: DishKind; className?: string; scale?: number; round?: boolean }) {
  return (
    <svg
      viewBox="-100 -70 200 140"
      preserveAspectRatio="xMidYMid slice"
      className={props.className}
      role="img"
      aria-label={props.kind}
      style={props.round ? { borderRadius: "999px" } : undefined}
    >
      <rect x={-100} y={-70} width={200} height={140} fill={FIELD[props.kind]} />
      {/* a printed halftone dot pattern on the field */}
      {Array.from({ length: 7 }, (_, row) =>
        Array.from({ length: 11 }, (_, col) => (
          <circle key={`${row}-${col}`} cx={-95 + col * 19 + (row % 2) * 9} cy={-64 + row * 21} r={1.6} fill="rgba(120,40,10,.10)" />
        )),
      )}
      <g transform={`scale(${props.scale ?? 0.92})`}>{DISH[props.kind]}</g>
    </svg>
  );
}

/** The home page picture: a spread of plates on the red counter. */
export function HeroSpread(props: { className?: string }) {
  return (
    <svg viewBox="0 0 560 300" preserveAspectRatio="xMinYMid slice" className={props.className} aria-hidden>
      <g transform="translate(150 175) scale(1.35)">{thali}</g>
      <g transform="translate(355 95) scale(1.05) rotate(10)">{pizza}</g>
      <g transform="translate(395 245) scale(1.05) rotate(-8)">{dosa}</g>
      <g transform="translate(520 150) scale(0.95)">{momos}</g>
      <g transform="translate(270 290) scale(0.6)">{coffee}</g>
    </svg>
  );
}
