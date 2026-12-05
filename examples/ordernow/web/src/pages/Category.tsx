import { Wrap } from "../App";
import { useCatalog } from "../lib/catalog";
import { ProductCard } from "../ui/Product";

export function CategoryPage(props: { id: string }) {
  const { data } = useCatalog();
  if (!data) return <Wrap className="py-10 text-stone-500">Loading…</Wrap>;
  const cat = data.categories.find((c) => c.id === props.id) ?? data.categories[0]!;
  const items = data.products.filter((p) => p.cat === cat.id);
  return (
    <Wrap className="pt-0">
      <div className="grid grid-cols-[96px_minmax(0,1fr)] border-x border-line sm:grid-cols-[230px_minmax(0,1fr)]">
        <nav className="sticky top-[86px] h-[calc(100vh-86px)] overflow-y-auto border-r border-line">
          {data.categories.map((c) => {
            const on = c.id === cat.id;
            const first = data.products.find((p) => p.cat === c.id);
            return (
              <a key={c.id} href={`#/c/${c.id}`} className={`flex items-center gap-3 border-l-4 px-3 py-3 text-[14px] sm:px-4 ${on ? "border-brand bg-[#eef8f1] font-bold" : "border-transparent text-stone-600 hover:bg-mist"}`}>
                <span className="h-12 w-12 shrink-0 overflow-hidden rounded-xl p-1" style={{ background: c.tint }}>
                  {first && <img src={first.photo} alt="" className="h-full w-full rounded-lg object-cover" />}
                </span>
                <span className="hidden sm:block">{c.name}</span>
              </a>
            );
          })}
        </nav>
        <section className="bg-mist">
          <div className="sticky top-[86px] z-10 border-b border-line bg-white px-5 py-4">
            <h1 className="text-[18px] font-extrabold">
              Buy {cat.name} online <span className="text-[14px] font-medium text-stone-500">· {items.length} items</span>
            </h1>
          </div>
          <div className="grid grid-cols-2 gap-3 p-3 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5">
            {items.map((p) => (
              <ProductCard key={p.id} p={p} />
            ))}
          </div>
        </section>
      </div>
    </Wrap>
  );
}
