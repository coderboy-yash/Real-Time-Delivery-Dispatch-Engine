// Bengaluru neighbourhoods ForkFleet serves. Restaurants and drivers are
// placed by zone (a real platform would geocode addresses).
export const ZONES = [
  { id: "indiranagar", name: "Indiranagar", lat: 12.9719, lng: 77.6412 },
  { id: "koramangala", name: "Koramangala", lat: 12.9352, lng: 77.6245 },
  { id: "hsr", name: "HSR Layout", lat: 12.9116, lng: 77.6474 },
  { id: "btm", name: "BTM Layout", lat: 12.9166, lng: 77.6101 },
  { id: "jayanagar", name: "Jayanagar", lat: 12.925, lng: 77.583 },
  { id: "jp-nagar", name: "JP Nagar", lat: 12.9077, lng: 77.5851 },
  { id: "basavanagudi", name: "Basavanagudi", lat: 12.9406, lng: 77.5738 },
  { id: "mg-road", name: "MG Road", lat: 12.9756, lng: 77.605 },
  { id: "domlur", name: "Domlur", lat: 12.9609, lng: 77.6387 },
  { id: "malleshwaram", name: "Malleshwaram", lat: 13.0035, lng: 77.57 },
  { id: "rajajinagar", name: "Rajajinagar", lat: 12.991, lng: 77.555 },
  { id: "hebbal", name: "Hebbal", lat: 13.0358, lng: 77.597 },
  { id: "marathahalli", name: "Marathahalli", lat: 12.9591, lng: 77.6974 },
  { id: "banashankari", name: "Banashankari", lat: 12.925, lng: 77.559 },
];

export const zoneById = (id) => ZONES.find((z) => z.id === id);

/** The nearest zone to a point (for seeded restaurants). */
export function nearestZone(p) {
  let best = ZONES[0], bd = Infinity;
  for (const z of ZONES) {
    const d = (z.lat - p.lat) ** 2 + (z.lng - p.lng) ** 2;
    if (d < bd) [best, bd] = [z, d];
  }
  return best;
}
