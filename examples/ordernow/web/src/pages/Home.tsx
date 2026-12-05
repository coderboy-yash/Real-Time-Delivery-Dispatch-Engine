import { useRef, type ReactNode } from "react";
import { Wrap } from "../App";
import { useCatalog } from "../lib/catalog";
import { address, useStore } from "../lib/store";
import { ProductCard } from "../ui/Product";

/** First photo of each aisle, for its tile. */
const TILE: Record<string, string> = {
  "fruits-vegetables": "tomato",
  "dairy-bread-eggs": "milk",
  munchies: "chips",
  "cold-drinks": "orange-juice",
  breakfast: "cornflakes",
  "atta-rice-dal": "basmati",
  "tea-coffee": "coffee-beans",
  "sweet-tooth": "chocolate",
};

export function Home(props: { onAddress: () => void }) {
  const { data, error } = useCatalog();
  const s = useStore();
  const a = address(s);

  if (error && !data) return <Wrap className="py-10 text-[#d23a1a]">{error}</Wrap>;
  if (!data) return <Wrap className="py-10 text-stone-500">Finding the fastest store near you…</Wrap>;
  if (!data.serviceable)
    return (
      <Wrap className="py-16 text-center">
        <img src="/photos/onion.jpg" alt="" className="mx-auto h-44 w-44 rounded-full object-cover grayscale" />
        <h1 className="mt-6 text-2xl font-extrabold">We're not at {a.text} yet</h1>
        <p className="mt-1 text-stone-500">OrderNow delivers within a few kilometres of its stores. We're expanding fast.</p>
        <button onClick={props.onAddress} className="mt-6 rounded-xl bg-brand px-6 py-3 font-bold text-white">
          Try another address
        </button>
      </Wrap>
    );

  return (
    <Wrap className="pt-5">
      {/* Banners */}
      <a href="#/c/fruits-vegetables" className="relative block h-[230px] overflow-hidden rounded-3xl bg-[#0f7a37]">
        <div className="absolute inset-y-0 right-0 flex w-[58%]">
          {["tomato", "carrot", "spinach", "lemon"].map((id, i) => (
            <img key={id} src={`/photos/${id}.jpg`} alt="" className={`h-full flex-1 object-cover ${i === 0 ? "rounded-l-3xl" : ""}`} />
          ))}
        </div>
        <div className="absolute inset-y-0 right-0 w-[58%] bg-gradient-to-r from-[#0f7a37] via-[#0f7a37]/30 to-transparent" />
        <div className="relative flex h-full max-w-[46%] flex-col justify-center px-10 text-white">
          <h1 className="text-[36px] leading-[1.1] font-extrabold">Fresh from the farm, at your door in {data.etaMin} minutes</h1>
          <p className="mt-2 text-[15px] opacity-90">Fruits, vegetables, dairy and more — picked and packed from a store near you.</p>
          <span className="mt-4 w-fit rounded-xl bg-white px-5 py-2.5 text-[14px] font-extrabold text-brand">Shop now</span>
        </div>
      </a>
      <div className="mt-5 grid gap-4 md:grid-cols-3">
        <Promo href="#/c/dairy-bread-eggs" bg="#e3f0fb" title="Morning essentials" sub="Milk, bread, eggs and curd before your chai" photo="bread" />
        <Promo href="#/c/munchies" bg="#ffefcc" title="Snack attack" sub="Chips, nachos and namkeen for movie night" photo="nachos" />
        <Promo href="#/c/sweet-tooth" bg="#fde2ee" title="Sweet cravings" sub="Ice cream, chocolate and mithai, chilled" photo="ice-cream" />
      </div>

      {/* Aisles */}
      <div className="mt-8 grid grid-cols-4 gap-x-4 gap-y-5 sm:grid-cols-8">
        {data.categories.map((c) => (
          <a key={c.id} href={`#/c/${c.id}`} className="group flex flex-col items-center gap-2 text-center">
            <span className="block aspect-square w-full overflow-hidden rounded-2xl p-2" style={{ background: c.tint }}>
              <img src={`/photos/${TILE[c.id]}.jpg`} alt="" className="h-full w-full rounded-xl object-cover transition group-hover:scale-105" />
            </span>
            <span className="text-[13px] leading-4 font-semibold">{c.name}</span>
          </a>
        ))}
      </div>

      {/* Rails */}
      {data.categories.map((c) => (
        <Rail key={c.id} title={c.name} href={`#/c/${c.id}`}>
          {data.products
            .filter((p) => p.cat === c.id)
            .map((p) => (
              <div key={p.id} className="w-[180px] shrink-0">
                <ProductCard p={p} />
              </div>
            ))}
        </Rail>
      ))}
      {data.busy && <p className="mt-6 text-center text-sm text-stone-500">All our riders nearby are busy — times may be a little longer.</p>}
    </Wrap>
  );
}

function Promo(props: { href: string; bg: string; title: string; sub: string; photo: string }) {
  return (
    <a href={props.href} className="group relative flex h-[190px] overflow-hidden rounded-3xl p-6" style={{ background: props.bg }}>
      <div className="relative z-10 max-w-[58%]">
        <h2 className="text-[22px] leading-tight font-extrabold">{props.title}</h2>
        <p className="mt-1.5 text-[13px] text-stone-600">{props.sub}</p>
        <span className="mt-4 inline-block rounded-lg bg-ink px-3.5 py-2 text-[13px] font-bold text-white">Order now</span>
      </div>
      <img src={`/photos/${props.photo}.jpg`} alt="" className="absolute -right-6 -bottom-6 h-[170px] w-[170px] rounded-full object-cover shadow-xl transition group-hover:scale-105" />
    </a>
  );
}

function Rail(props: { title: string; href: string; children: ReactNode }) {
  const track = useRef<HTMLDivElement>(null);
  const move = (d: number) => track.current?.scrollBy({ left: d * 600, behavior: "smooth" });
  return (
    <section className="relative mt-10">
      <div className="mb-3 flex items-center justify-between">
        <h2 className="text-[24px] font-extrabold">{props.title}</h2>
        <a href={props.href} className="text-[17px] font-bold text-brand">
          see all
        </a>
      </div>
      <div ref={track} className="no-scrollbar flex gap-4 overflow-x-auto scroll-smooth pb-2">
        {props.children}
      </div>
      {[-1, 1].map((d) => (
        <button
          key={d}
          onClick={() => move(d)}
          aria-label={d < 0 ? "Scroll left" : "Scroll right"}
          className={`absolute top-1/2 z-10 hidden h-10 w-10 items-center justify-center rounded-full border border-line bg-white shadow-md lg:flex ${d < 0 ? "-left-5" : "-right-5"}`}
        >
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" aria-hidden>
            <path d={d < 0 ? "M15 6l-6 6 6 6" : "M9 6l6 6-6 6"} />
          </svg>
        </button>
      ))}
    </section>
  );
}
