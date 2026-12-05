import { useEffect, useState } from "react";

export type Route =
  | { page: "home" }
  | { page: "restaurant"; id: string }
  | { page: "order"; id: string }
  | { page: "orders" }
  | { page: "credits" }
  | { page: "checkout" }
  | { page: "admin-restaurants" }
  | { page: "admin-menu"; id: string }
  | { page: "admin-drivers" }
  | { page: "admin-orders" }
  | { page: "admin-live" };

function parse(): Route {
  const [a, b, c] = window.location.hash.replace(/^#\/?/, "").split("?")[0]!.split("/");
  if (a === "r" && b) return { page: "restaurant", id: b };
  if (a === "order" && b) return { page: "order", id: b };
  if (a === "orders") return { page: "orders" };
  if (a === "credits") return { page: "credits" };
  if (a === "checkout") return { page: "checkout" };
  if (a === "admin") {
    if (b === "restaurants" && c) return { page: "admin-menu", id: c };
    if (b === "drivers") return { page: "admin-drivers" };
    if (b === "orders") return { page: "admin-orders" };
    if (b === "live") return { page: "admin-live" };
    return { page: "admin-restaurants" };
  }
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
export const isAdmin = (r: Route) => r.page.startsWith("admin");

/** A query parameter of the current hash route (#/?q=dosa). */
export const hashParam = (name: string) => new URLSearchParams(window.location.hash.split("?")[1] ?? "").get(name) ?? "";
