import { useEffect, useState } from "react";

type Credit = { title: string; author: string; license: string; licenseUrl: string; source: string };

/** Photo credits: required by the CC BY / CC BY-SA licences of the photos. */
export function CreditsPage() {
  const [credits, setCredits] = useState<Record<string, Credit>>({});
  useEffect(() => {
    void fetch("/photos/credits.json").then((r) => r.json()).then(setCredits);
    void fetch("/photos/items/credits.json")
      .then((r) => (r.ok ? r.json() : {}))
      .then((items: Record<string, Credit>) => setCredits((c) => ({ ...c, ...items })));
  }, []);
  const list = Object.entries(credits);
  return (
    <>
      <h1 className="text-[clamp(30px,3.6vw,42px)] font-extrabold">Photo credits</h1>
      <p className="mt-2 max-w-[65ch] text-stone-600">
        BiteRush is a demo. Its food photos come from Wikimedia Commons under free licences (CC0, CC BY, CC BY-SA); they are shown
        resized but otherwise unchanged. Thank you to the photographers.
      </p>
      <div className="mt-6 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {list.map(([key, c]) => (
          <a key={key} href={c.source} target="_blank" rel="noreferrer" className="flex gap-3 rounded-2xl bg-paper p-3 ring-1 ring-ink/8 hover:ring-brand">
            <img src={`/photos/${key}.jpg`} alt="" className="h-16 w-20 shrink-0 rounded-lg object-cover" loading="lazy" />
            <div className="min-w-0 text-sm">
              <div className="truncate font-semibold">{c.title}</div>
              <div className="truncate text-stone-600">{c.author}</div>
              <div className="text-xs text-stone-500">{c.license}</div>
            </div>
          </a>
        ))}
      </div>
    </>
  );
}
