/** Formats a number Indian-style (1,00,000), or "—" when unknown. */
export function num(n: number | null | undefined, maxDigits = 0): string {
  if (n == null) return "—";
  return n.toLocaleString("en-IN", { maximumFractionDigits: maxDigits });
}
