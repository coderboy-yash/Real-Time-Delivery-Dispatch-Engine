import { useEffect, useState } from "react";

export type Page = "platform" | "clients" | "partner" | "docs";
const PAGES: readonly Page[] = ["platform", "clients", "partner", "docs"];

export type Route = { page: Page; sub: string };

function current(): Route {
  const [first = "", sub = ""] = window.location.hash.replace(/^#\/?/, "").split("/");
  if (first === "developers") return { page: "docs", sub: "rider-stream" }; // old link
  const page = (PAGES as readonly string[]).includes(first) ? (first as Page) : "platform"; // old #/live, #/system too
  return { page, sub };
}

/** Tiny hash router (#/platform, #/clients/<app id>, #/docs/quickstart, ...):
 *  links are shareable and the back button works, without a routing library. */
export function useHashRoute(): Route {
  const [route, setRoute] = useState<Route>(current);
  useEffect(() => {
    const onChange = () => setRoute(current());
    window.addEventListener("hashchange", onChange);
    return () => window.removeEventListener("hashchange", onChange);
  }, []);
  return route;
}
