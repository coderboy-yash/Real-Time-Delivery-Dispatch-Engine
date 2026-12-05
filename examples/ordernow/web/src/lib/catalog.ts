import { createContext, useContext, useEffect, useState } from "react";
import { api, type Catalog } from "./api";
import { address, useStore } from "./store";

type CatalogState = { data: Catalog | null; error: string | null };
export const CatalogContext = createContext<CatalogState>({ data: null, error: null });
export const useCatalog = () => useContext(CatalogContext);

/** Loads the catalogue for the chosen address (refreshed every 30 s: stock
 *  and the delivery promise change as riders come and go). */
export function useCatalogLoader(): CatalogState {
  const s = useStore();
  const a = address(s);
  const [state, setState] = useState<CatalogState>({ data: null, error: null });
  useEffect(() => {
    let live = true;
    const load = () =>
      api<Catalog>("GET", `/api/catalog?lat=${a.lat}&lng=${a.lng}`)
        .then((c) => live && setState({ data: c, error: null }))
        .catch((e) => live && setState((x) => ({ ...x, error: e instanceof Error ? e.message : String(e) })));
    void load();
    const t = window.setInterval(load, 30_000);
    return () => {
      live = false;
      window.clearInterval(t);
    };
  }, [a.lat, a.lng]);
  return state;
}
