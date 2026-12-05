import type { Restaurant } from "../lib/api";

/** Restaurant artwork: a gradient with the cuisine's emoji (no stock photos). */
export function Art(props: { r: Restaurant; className?: string; big?: boolean }) {
  const { from, to, emoji } = props.r.art;
  return (
    <div className={`flex items-center justify-center ${props.className ?? ""}`} style={{ background: `linear-gradient(135deg, ${from}, ${to})` }}>
      <span className={props.big ? "text-7xl" : "text-6xl"} style={{ filter: "drop-shadow(0 4px 8px rgba(0,0,0,.25))" }}>
        {emoji}
      </span>
    </div>
  );
}

export function VegMark(props: { veg: boolean }) {
  const c = props.veg ? "#15803d" : "#b91c1c";
  return (
    <span title={props.veg ? "Vegetarian" : "Non-vegetarian"} className="inline-flex h-3.5 w-3.5 items-center justify-center border-[1.5px]" style={{ borderColor: c }}>
      <span className="h-1.5 w-1.5 rounded-full" style={{ background: c }} />
    </span>
  );
}
