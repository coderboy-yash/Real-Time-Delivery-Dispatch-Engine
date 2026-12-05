/** The Indian veg / non-veg mark: a dot in a square. */
export function VegMark(props: { veg: boolean }) {
  const c = props.veg ? "#1f8a3a" : "#b91c1c";
  return (
    <span title={props.veg ? "Vegetarian" : "Non-vegetarian"} className="inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-[3px] border-[1.5px] bg-white" style={{ borderColor: c }}>
      {props.veg ? <span className="h-2 w-2 rounded-full" style={{ background: c }} /> : <span className="h-0 w-0 border-x-[4.5px] border-b-[8px] border-x-transparent" style={{ borderBottomColor: c }} />}
    </span>
  );
}
