// Small geometry for moving a marker along a road polyline. Distances use a
// local flat-earth approximation — fine over a few kilometres.

export type LngLat = [number, number];

const M_PER_DEG_LAT = 110_540;
const mPerDegLng = (lat: number) => 111_320 * Math.cos((lat * Math.PI) / 180);

export function distM(a: LngLat, b: LngLat): number {
  const dx = (b[0] - a[0]) * mPerDegLng(a[1]);
  const dy = (b[1] - a[1]) * M_PER_DEG_LAT;
  return Math.hypot(dx, dy);
}

/** A polyline with cumulative distances. */
export class RoadPath {
  readonly cum: number[];
  constructor(readonly pts: LngLat[]) {
    this.cum = [0];
    for (let i = 1; i < pts.length; i++) this.cum.push(this.cum[i - 1]! + distM(pts[i - 1]!, pts[i]!));
  }
  get length() {
    return this.cum[this.cum.length - 1] ?? 0;
  }

  /** The point at distance s along the path. */
  at(s: number): LngLat {
    const p = this.pts;
    if (p.length === 0) return [0, 0];
    if (s <= 0) return p[0]!;
    for (let i = 1; i < p.length; i++) {
      if (this.cum[i]! >= s) {
        const seg = this.cum[i]! - this.cum[i - 1]!;
        const t = seg > 0 ? (s - this.cum[i - 1]!) / seg : 0;
        return [p[i - 1]![0] + (p[i]![0] - p[i - 1]![0]) * t, p[i - 1]![1] + (p[i]![1] - p[i - 1]![1]) * t];
      }
    }
    return p[p.length - 1]!;
  }

  /** Where q falls on the path: distance along it, and how far off it is. */
  project(q: LngLat): { s: number; off: number } {
    let best = { s: 0, off: Infinity };
    const k = mPerDegLng(q[1]);
    for (let i = 1; i < this.pts.length; i++) {
      const a = this.pts[i - 1]!,
        b = this.pts[i]!;
      const ax = (a[0] - q[0]) * k,
        ay = (a[1] - q[1]) * M_PER_DEG_LAT;
      const bx = (b[0] - q[0]) * k,
        by = (b[1] - q[1]) * M_PER_DEG_LAT;
      const dx = bx - ax,
        dy = by - ay;
      const len2 = dx * dx + dy * dy;
      const t = len2 > 0 ? Math.max(0, Math.min(1, -(ax * dx + ay * dy) / len2)) : 0;
      const off = Math.hypot(ax + dx * t, ay + dy * t);
      if (off < best.off) best = { s: this.cum[i - 1]! + t * Math.sqrt(len2), off };
    }
    return best;
  }

  /** The rest of the path from distance s. */
  from(s: number): LngLat[] {
    const out: LngLat[] = [this.at(s)];
    for (let i = 0; i < this.pts.length; i++) if (this.cum[i]! > s) out.push(this.pts[i]!);
    return out;
  }
}
