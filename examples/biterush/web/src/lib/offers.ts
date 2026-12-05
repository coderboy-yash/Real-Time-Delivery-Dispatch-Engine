import type { Offer, Restaurant } from "./api";

/** "40% OFF UPTO ₹100" / "₹50 OFF ABOVE ₹199" — the card strip. */
export function offerTitle(o: Offer): string {
  return o.type === "percent" ? `${o.pct}% OFF UPTO ₹${o.upTo}` : `₹${o.amount} OFF ABOVE ₹${o.minOrder}`;
}

/** Same rule as the backend (which computes the real bill). */
export function discountFor(o: Offer | undefined, itemTotal: number): number {
  if (!o || itemTotal < o.minOrder) return 0;
  return o.type === "percent" ? Math.min(Math.round((itemTotal * o.pct) / 100), o.upTo) : Math.min(o.amount, itemTotal);
}

export const deliveryFee = (m: number) => 25 + Math.max(0, Math.ceil((m - 3000) / 1000)) * 8;

/** The bill as the backend will compute it (shown before ordering). */
export function estimateBill(r: Restaurant, itemTotal: number, distanceM: number) {
  const discount = discountFor(r.offer, itemTotal);
  const bill = {
    itemTotal,
    discount,
    offerCode: discount ? r.offer?.code : undefined,
    deliveryFee: deliveryFee(distanceM),
    platformFee: 5,
    taxes: Math.round((itemTotal - discount) * 0.05),
    total: 0,
  };
  bill.total = bill.itemTotal - bill.discount + bill.deliveryFee + bill.platformFee + bill.taxes;
  return bill;
}

export const ratingsLabel = (n?: number) => (!n ? "New" : n >= 1000 ? `${(n / 1000).toFixed(1).replace(".0", "")}K+ ratings` : `${n} ratings`);
export const etaRange = (min: number) => `${min}–${min + 5} mins`;
export const isPureVeg = (r: Restaurant) => (r.menu ?? []).every((s) => s.items.every((i) => i.veg));
