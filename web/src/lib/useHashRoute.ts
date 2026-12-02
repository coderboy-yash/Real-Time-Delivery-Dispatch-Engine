import { useEffect, useState } from "react";

export type Page = "live" | "developers" | "system";
const PAGES: readonly Page[] = ["live", "developers", "system"];

function current(): Page {
  const p = window.location.hash.replace(/^#\/?/, "");
  return (PAGES as readonly string[]).includes(p) ? (p as Page) : "live";
}

/** Tiny hash router (#/live, #/developers, #/system): links are shareable
 *  and the back button works, without a routing library. */
export function useHashRoute(): Page {
  const [page, setPage] = useState<Page>(current);
  useEffect(() => {
    const onChange = () => setPage(current());
    window.addEventListener("hashchange", onChange);
    return () => window.removeEventListener("hashchange", onChange);
  }, []);
  return page;
}
