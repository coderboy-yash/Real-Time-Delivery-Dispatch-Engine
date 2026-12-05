import { useSyncExternalStore } from "react";
import type { Product } from "./api";

export type Address = { id: string; label: string; text: string; lat: number; lng: number };
export const ADDRESSES: Address[] = [
  { id: "home", label: "Home", text: "19th Main, HSR Layout Sector 2", lat: 12.9105, lng: 77.638 },
  { id: "work", label: "Work", text: "Embassy Golf Links, Domlur", lat: 12.9539, lng: 77.644 },
  { id: "pg", label: "PG", text: "BTM Layout 2nd Stage", lat: 12.9166, lng: 77.6101 },
  { id: "friend", label: "Friend's place", text: "100 Feet Road, Indiranagar", lat: 12.9784, lng: 77.6408 },
  { id: "parents", label: "Parents", text: "Rajajinagar 2nd Block", lat: 12.991, lng: 77.555 },
  { id: "cousin", label: "Cousin", text: "Yelahanka New Town", lat: 13.1007, lng: 77.5963 },
];

type CartLine = { product: Product; qty: number };
type State = { addressId: string; cart: CartLine[]; orders: string[]; cartOpen: boolean };

const KEY = "ordernow.state.v1";
let state: State = (() => {
  const base: State = { addressId: "home", cart: [], orders: [], cartOpen: false };
  try {
    return { ...base, ...JSON.parse(localStorage.getItem(KEY) ?? "{}"), cartOpen: false };
  } catch {
    return base;
  }
})();
const listeners = new Set<() => void>();
function set(next: Partial<State>) {
  state = { ...state, ...next };
  const { cartOpen, ...persist } = state;
  void cartOpen;
  localStorage.setItem(KEY, JSON.stringify(persist));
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
export const openCart = (open: boolean) => set({ cartOpen: open });
export const qtyIn = (s: State, id: string) => s.cart.find((l) => l.product.id === id)?.qty ?? 0;
export function changeQty(product: Product, delta: number) {
  const cart = state.cart.map((l) => ({ ...l }));
  const line = cart.find((l) => l.product.id === product.id);
  if (line) line.qty = Math.min(20, line.qty + delta);
  else if (delta > 0) cart.push({ product, qty: delta });
  set({ cart: cart.filter((l) => l.qty > 0) });
}
export const clearCart = () => set({ cart: [] });
export const rememberOrder = (id: string) => set({ orders: [id, ...state.orders.filter((o) => o !== id)].slice(0, 30) });
