export type Category = { id: string; name: string; tint: string };
export type Product = { id: string; cat: string; name: string; unit: string; price: number; mrp: number; photo: string; inStock: boolean; left?: number };
export type Catalog = { serviceable: boolean; etaMin: number | null; busy: boolean; categories: Category[]; products: Product[] };
export type Bill = { itemTotal: number; mrpTotal: number; saved: number; deliveryFee: number; handling: number; total: number; freeDeliveryAbove: number };
export type Order = {
  id: string;
  lines: { id: string; name: string; unit: string; price: number; mrp: number; qty: number; photo: string }[];
  bill: Bill;
  etaMin: number;
  address: { label: string; text: string };
  trackingToken: string;
  placedAt: string;
  cancelledAt?: string;
  deliveryStatus: string | null;
};

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, { method, headers: body ? { "Content-Type": "application/json" } : undefined, body: body ? JSON.stringify(body) : undefined });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error ?? `HTTP ${res.status}`);
  return data as T;
}

export const rupees = (n: number) => `₹${n.toLocaleString("en-IN")}`;
export const off = (p: { price: number; mrp: number }) => (p.mrp > p.price ? Math.round(((p.mrp - p.price) / p.mrp) * 100) : 0);

/** Same rule as the backend: free delivery from ₹199, ₹4 handling. */
export function estimateBill(lines: { price: number; mrp: number; qty: number }[]): Bill {
  const itemTotal = lines.reduce((n, l) => n + l.price * l.qty, 0);
  const mrpTotal = lines.reduce((n, l) => n + l.mrp * l.qty, 0);
  const deliveryFee = itemTotal >= 199 ? 0 : 25;
  return { itemTotal, mrpTotal, saved: mrpTotal - itemTotal, deliveryFee, handling: 4, total: itemTotal + deliveryFee + 4, freeDeliveryAbove: 199 };
}
