import { useEffect, useState } from "react";
import { api } from "../../lib/api";

/** Live ops: every BiteRush rider and live order on one map. Dispatch
 *  Engine hosts the map; our server only asks it for a read-only link. */
export function AdminLive() {
  const [url, setUrl] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    api<{ url: string }>("GET", "/api/admin/live")
      .then((r) => {
        const u = new URL(r.url);
        u.searchParams.set("accent", "e0261b"); // our red on the engine's map
        setUrl(u.toString());
      })
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }, []);
  return (
    <div>
      <div className="mb-4 flex items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-extrabold">Live ops</h1>
          <p className="mt-1 text-[15px] text-stone-500">Every delivery partner on shift and every order on its way, live.</p>
        </div>
        {url && (
          <a href={url} target="_blank" rel="noreferrer" className="text-[14px] font-semibold text-brand hover:underline">
            Open full screen ↗
          </a>
        )}
      </div>
      {error && <p className="rounded-2xl bg-red-50 p-4 text-[15px] text-red-700">Could not open live ops: {error}</p>}
      {!url && !error && <div className="h-[72vh] animate-pulse rounded-2xl bg-mist" />}
      {url && <iframe title="Live ops" src={url} className="h-[72vh] w-full rounded-2xl border border-ink/10 bg-white" />}
    </div>
  );
}
