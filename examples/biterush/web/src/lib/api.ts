// Calls to BiteRush's own backend.

export type Point = { lat: number; lng: number };

export type MenuItem = { id: string; name: string; price: number; veg: boolean; desc: string; bestseller?: boolean; photo?: string };

export type Offer =
  | { type: "percent"; pct: number; upTo: number; minOrder: number; code: string }
  | { type: "flat"; amount: number; minOrder: number; code: string };
export type Restaurant = {
  id: string;
  name: string;
  cuisine: string;
  area: string;
  address: string;
  location: Point;
  rating: number;
  priceForTwo: number;
  prepMin: number;
  art: { kind?: string; emoji?: string; from?: string; to?: string };
  offer?: Offer;
  ratingsCount?: number;
  pureVeg?: boolean;
  menu?: { section: string; items: MenuItem[] }[];
};

export type Order = {
  id: string;
  restaurant: { id: string; name: string; area: string; prepMin: number; kind?: string };
  lines: { id: string; name: string; price: number; qty: number; veg: boolean; photo?: string }[];
  bill: { itemTotal: number; discount?: number; offerCode?: string; deliveryFee: number; platformFee: number; taxes: number; total: number };
  address: { label: string; text: string };
  distanceM: number;
  trackingToken: string;
  placedAt: string;
  cancelledAt?: string;
  deliveryStatus: string | null; // Dispatch Engine job status
};

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: body ? { "Content-Type": "application/json" } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error ?? `HTTP ${res.status}`);
  return data as T;
}

export const rupees = (n: number) => `₹${n.toLocaleString("en-IN")}`;
