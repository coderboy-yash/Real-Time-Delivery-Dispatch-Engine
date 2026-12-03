/** One colour per dispatch instance, used for its zones on the map and in
 *  the cluster panel. Picked to read clearly on the black map. */
const PALETTE = ["#ef4444", "#38bdf8", "#e5e5e5", "#a78bfa", "#34d399"];

export function instanceColor(id: string): string {
  const n = Number(id.match(/(\d+)$/)?.[1] ?? NaN);
  if (!Number.isNaN(n) && n >= 1) return PALETTE[(n - 1) % PALETTE.length]!;
  let h = 0;
  for (const ch of id) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  return PALETTE[h % PALETTE.length]!;
}
