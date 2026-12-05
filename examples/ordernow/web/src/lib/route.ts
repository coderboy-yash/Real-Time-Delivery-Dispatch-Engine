import { useEffect, useState } from "react";

export type Route = { page: "home" } | { page: "category"; id: string } | { page: "search"; q: string } | { page: "order"; id: string } | { page: "orders" } | { page: "credits" } | { page: "admin-live" };

function parse(): Route {
  const [path, query] = window.location.hash.replace(/^#\/?/, "").split("?");
  const [a, b] = (path ?? "").split("/");
  if (a === "c" && b) return { page: "category", id: b };
  if (a === "s") return { page: "search", q: new URLSearchParams(query ?? "").get("q") ?? "" };
  if (a === "order" && b) return { page: "order", id: b };
  if (a === "orders") return { page: "orders" };
  if (a === "credits") return { page: "credits" };
  if (a === "admin") return { page: "admin-live" };
  return { page: "home" };
}

export function useRoute(): Route {
  const [r, setR] = useState(parse);
  useEffect(() => {
    const on = () => {
      setR(parse());
      window.scrollTo(0, 0);
    };
    window.addEventListener("hashchange", on);
    return () => window.removeEventListener("hashchange", on);
  }, []);
  return r;
}

export const go = (hash: string) => (window.location.hash = hash);
