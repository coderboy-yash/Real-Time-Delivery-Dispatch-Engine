import { off, rupees, type Product } from "../lib/api";
import { useCatalog } from "../lib/catalog";
import { changeQty, qtyIn, useStore } from "../lib/store";

/** The product card: photo, delivery time, name, pack size, price, ADD. */
export function ProductCard(props: { p: Product }) {
  const { p } = props;
  const { data } = useCatalog();
  const discount = off(p);
  return (
    <div className="relative flex h-full flex-col rounded-2xl border border-line bg-white p-3 shadow-[0_0_10px_rgba(0,0,0,.04)]">
      <div className="relative">
        <img src={p.photo} alt={p.name} loading="lazy" className={`aspect-square w-full rounded-xl object-cover ${p.inStock ? "" : "opacity-40 grayscale"}`} />
        {discount > 0 && p.inStock && (
          <span className="absolute top-0 left-2 rounded-b-lg bg-[#256fef] px-1.5 pt-0.5 pb-1 text-center text-[10px] leading-tight font-extrabold text-white">
            {discount}%
            <br />
            OFF
          </span>
        )}
        {!p.inStock && <span className="absolute inset-x-3 top-1/2 -translate-y-1/2 rounded-lg bg-ink/80 py-1.5 text-center text-xs font-bold text-white">Out of stock</span>}
      </div>
      <span className="mt-3 inline-flex w-fit items-center gap-1 rounded-md bg-mist px-1.5 py-0.5 text-[10px] font-extrabold text-stone-600 uppercase">
        <Clock /> {data?.etaMin ?? "–"} mins
      </span>
      <h3 className="mt-2 line-clamp-2 min-h-[40px] text-[14px] leading-5 font-semibold">{p.name}</h3>
      <div className="mt-1 text-[13px] text-stone-500">{p.unit}</div>
      {p.left && <div className="mt-1 text-[12px] font-bold text-[#e0541b]">Only {p.left} left</div>}
      <div className="mt-auto flex items-end justify-between gap-2 pt-3">
        <div className="leading-tight">
          <div className="text-[14px] font-extrabold">{rupees(p.price)}</div>
          {p.mrp > p.price && <div className="text-[12px] text-stone-400 line-through">{rupees(p.mrp)}</div>}
        </div>
        <AddButton p={p} />
      </div>
    </div>
  );
}

export function AddButton(props: { p: Product; wide?: boolean }) {
  const s = useStore();
  const q = qtyIn(s, props.p.id);
  const size = props.wide ? "h-9 w-[86px]" : "h-9 w-[70px]";
  if (!props.p.inStock && q === 0)
    return <span className={`${size} flex items-center justify-center rounded-lg border border-line text-[12px] font-bold text-stone-400`}>N/A</span>;
  if (q === 0)
    return (
      <button onClick={() => changeQty(props.p, 1)} className={`${size} rounded-lg border border-brand bg-[#f7fff9] text-[14px] font-extrabold text-brand hover:bg-brand hover:text-white`}>
        ADD
      </button>
    );
  return (
    <div className={`${size} flex items-center justify-between rounded-lg bg-brand text-[14px] font-extrabold text-white`}>
      <button onClick={() => changeQty(props.p, -1)} className="h-full px-2.5" aria-label="One less">
        −
      </button>
      {q}
      <button onClick={() => changeQty(props.p, 1)} className="h-full px-2.5" aria-label="One more">
        +
      </button>
    </div>
  );
}

export function Clock() {
  return (
    <svg width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round" aria-hidden>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 7v5l3 2" />
    </svg>
  );
}
