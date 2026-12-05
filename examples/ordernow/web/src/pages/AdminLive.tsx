import { useEffect, useState } from "react";
import { api } from "../lib/api";

/** OrderNow admin → Live ops: every rider and live order across our dark
 *  stores. Dispatch Engine hosts the map; our server only asks it for a
 *  read-only link. */
export function AdminLive() {
  const [url, setUrl] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    api<{ url: string }>("GET", "/api/admin/live")
      .then((r) => {
        const u = new URL(r.url);
        u.searchParams.set("accent", "128a3e"); // our green on the engine's map
        setUrl(u.toString());
      })
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }, []);
  return (
    <div className="flex h-screen flex-col bg-mist">
      <header className="flex h-14 shrink-0 items-center gap-4 border-b border-line bg-white px-6">
        <span className="text-[19px] font-extrabold">
          order<span className="text-brand">now</span>
        </span>
        <span className="text-[14px] font-semibold text-stone-500">Admin · Live ops</span>
        <span className="hidden text-[13px] text-stone-500 md:inline">Every rider and order across our dark stores, live</span>
        <a href="#/" className="ml-auto rounded-lg border border-line px-3 py-1.5 text-[13px] font-semibold hover:bg-mist">
          Customer app
        </a>
        {url && (
          <a href={url} target="_blank" rel="noreferrer" className="text-[13px] font-semibold text-brand hover:underline">
            Full screen ↗
          </a>
        )}
      </header>
      <main className="min-h-0 flex-1">
        {error && <p className="m-6 rounded-xl bg-red-50 p-4 text-[14px] text-red-700">Could not open live ops: {error}</p>}
        {url && <iframe title="Live ops" src={url} className="h-full w-full border-0 bg-white" />}
      </main>
    </div>
  );
}
