import { useSyncExternalStore } from "react";
import type { MenuItem, Point, Restaurant } from "./api";

// Tiny client state kept in localStorage: chosen address, cart, past orders.

export type Address = Point & { id: string; label: string; text: string };

export const ADDRESSES: Address[] = [
  { id: "home", label: "Home", text: "19th Main, HSR Layout Sector 2", lat: 12.9105, lng: 77.638 },
  { id: "work", label: "Work", text: "Embassy Golf Links, Domlur", lat: 12.9539, lng: 77.644 },
  { id: "pg", label: "PG", text: "BTM Layout 2nd Stage", lat: 12.9166, lng: 77.6101 },
  { id: "friend", label: "Friend's place", text: "100 Feet Road, Indiranagar", lat: 12.9784, lng: 77.6408 },
  { id: "parents", label: "Parents", text: "Rajajinagar 2nd Block", lat: 12.991, lng: 77.555 },
  { id: "studio", label: "Studio", text: "Banashankari 2nd Stage", lat: 12.925, lng: 77.559 },
];

export type CartLine = { item: MenuItem; qty: number };
export type Cart = { restaurant: Pick<Restaurant, "id" | "name" | "area"> | null; lines: CartLine[] };

type State = { addressId: string; cart: Cart; orders: string[] };

const KEY = "forkfleet.state.v1";
let state: State = (() => {
  try {
    return { addressId: "home", cart: { restaurant: null, lines: [] }, orders: [], ...JSON.parse(localStorage.getItem(KEY) ?? "{}") };
  } catch {
    return { addressId: "home", cart: { restaurant: null, lines: [] }, orders: [] };
  }
})();
const listeners = new Set<() => void>();

function set(next: Partial<State>) {
  state = { ...state, ...next };
  localStorage.setItem(KEY, JSON.stringify(state));
  listeners.forEach((l) => l());
}

export function useStore(): State {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => state,
  );
}

export const address = (s: State) => ADDRESSES.find((a) => a.id === s.addressId) ?? ADDRESSES[0]!;
export const setAddress = (id: string) => set({ addressId: id });

/** Adds or removes one of an item. A cart holds one restaurant's items. */
export function changeQty(restaurant: Restaurant, item: MenuItem, delta: number): boolean {
  let { cart } = state;
  if (cart.restaurant && cart.restaurant.id !== restaurant.id) {
    if (!window.confirm(`Your cart has items from ${cart.restaurant.name}. Start a new cart from ${restaurant.name}?`)) return false;
    cart = { restaurant: null, lines: [] };
  }
  const lines = cart.lines.map((l) => ({ ...l }));
  const line = lines.find((l) => l.item.id === item.id);
  if (line) line.qty += delta;
  else if (delta > 0) lines.push({ item, qty: delta });
  const kept = lines.filter((l) => l.qty > 0);
  set({
    cart: kept.length
      ? { restaurant: { id: restaurant.id, name: restaurant.name, area: restaurant.area }, lines: kept }
      : { restaurant: null, lines: [] },
  });
  return true;
}

export const clearCart = () => set({ cart: { restaurant: null, lines: [] } });
export const rememberOrder = (id: string) => set({ orders: [id, ...state.orders.filter((o) => o !== id)].slice(0, 30) });

export function distanceM(a: Point, b: Point): number {
  const R = 6371000,
    rad = Math.PI / 180;
  const dLat = (b.lat - a.lat) * rad,
    dLng = (b.lng - a.lng) * rad;
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(a.lat * rad) * Math.cos(b.lat * rad) * Math.sin(dLng / 2) ** 2;
  return 2 * R * Math.asin(Math.sqrt(h));
}

export const DELIVERY_RADIUS_M = 7000;

/** A rough promise shown before ordering: prep time + ~3 min per km + buffer. */
export const promiseMin = (r: Restaurant, m: number) => Math.round(r.prepMin + (m / 1000) * 3 + 5);
