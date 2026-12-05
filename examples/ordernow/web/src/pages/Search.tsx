import { Wrap } from "../App";
import { useCatalog } from "../lib/catalog";
import { ProductCard } from "../ui/Product";

export function SearchPage(props: { q: string }) {
  const { data } = useCatalog();
  const q = props.q.trim().toLowerCase();
  const items = (data?.products ?? []).filter((p) => !q || `${p.name} ${p.unit} ${p.cat.replaceAll("-", " ")}`.toLowerCase().includes(q));
  return (
    <Wrap className="py-6">
      <h1 className="text-[20px] font-extrabold">{q ? `Showing results for "${props.q}"` : "Search for groceries"}</h1>
      {data && items.length === 0 && <p className="mt-8 text-center text-stone-500">Nothing found. Try "milk", "chips" or "atta".</p>}
      <div className="mt-5 grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5 xl:grid-cols-6">
        {items.map((p) => (
          <ProductCard key={p.id} p={p} />
        ))}
      </div>
    </Wrap>
  );
}
