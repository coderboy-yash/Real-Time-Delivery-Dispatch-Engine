import { useEffect, useState } from "react";

export type Route = { page: "home" } | { page: "restaurant"; id: string } | { page: "order"; id: string } | { page: "orders" };

function parse(): Route {
  const [a, b] = window.location.hash.replace(/^#\/?/, "").split("/");
  if (a === "r" && b) return { page: "restaurant", id: b };
  if (a === "order" && b) return { page: "order", id: b };
  if (a === "orders") return { page: "orders" };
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
