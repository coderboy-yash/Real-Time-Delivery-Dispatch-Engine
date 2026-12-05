import { useEffect, useState } from "react";
import { Wrap } from "../App";

type Credit = { title: string; author: string; license: string; source: string };

export function CreditsPage() {
  const [c, setC] = useState<Record<string, Credit>>({});
  useEffect(() => void fetch("/photos/credits.json").then((r) => r.json()).then(setC), []);
  return (
    <Wrap className="py-6">
      <h1 className="text-[24px] font-extrabold">Photo credits</h1>
      <p className="mt-1 max-w-[65ch] text-stone-600">OrderNow is a demo. Product photos come from Wikimedia Commons under free licences, shown resized and otherwise unchanged.</p>
      <div className="mt-5 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {Object.entries(c).map(([id, x]) => (
          <a key={id} href={x.source} target="_blank" rel="noreferrer" className="flex gap-3 rounded-xl border border-line p-3 hover:border-brand">
            <img src={`/photos/${id}.jpg`} alt="" className="h-14 w-14 shrink-0 rounded-lg object-cover" />
            <span className="min-w-0 text-[13px]">
              <span className="block truncate font-semibold">{x.title}</span>
              <span className="block truncate text-stone-600">{x.author}</span>
              <span className="text-stone-500">{x.license}</span>
            </span>
          </a>
        ))}
      </div>
    </Wrap>
  );
}
