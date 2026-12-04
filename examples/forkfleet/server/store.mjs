// ForkFleet's own data: restaurants (with menus), drivers, orders. JSON
// files in .data/ — a stand-in for ForkFleet's database. Dispatch Engine
// stores none of this.

import { existsSync, readFileSync, writeFileSync, renameSync } from "node:fs";
import { join } from "node:path";
import { ZONES, nearestZone } from "./zones.mjs";

export class Store {
  constructor(dir, seedRestaurants) {
    this.dir = dir;
    this.restaurants = this.#load("restaurants.json", () =>
      seedRestaurants.map((r) => ({ ...r, zone: nearestZone(r.location).id, open: true })),
    );
    this.drivers = this.#load("drivers.json", seedDrivers);
    this.orders = this.#load("orders.json", () => []);
  }

  #load(file, seed) {
    const path = join(this.dir, file);
    if (existsSync(path)) return JSON.parse(readFileSync(path, "utf8"));
    const data = seed();
    this.#write(file, data);
    return data;
  }

  #write(file, data) {
    const path = join(this.dir, file);
    writeFileSync(path + ".tmp", JSON.stringify(data, null, 1));
    renameSync(path + ".tmp", path); // never leave a half-written file
  }

  save(what) {
    this.#write(`${what}.json`, this[what]);
  }
}

const FIRST = ["Ravi", "Asha", "Imran", "Kavya", "Suresh", "Meena", "Vikram", "Nisha", "Farhan",
  "Lakshmi", "Rahul", "Sneha", "Kiran", "Pooja", "Arjun", "Divya", "Naveen", "Ayesha"];
const LAST = ["Kumar", "Rao", "Khan", "Reddy", "Gowda", "Nair", "Shetty", "Iyer", "Pasha", "Murthy", "Singh", "Das", "Patil", "Joshi"];
const VEHICLES = ["scooter", "bike", "scooter", "bike", "bicycle"];

/** A starter team so the demo works out of the box: two drivers in each of
 *  the busiest zones, on shift. Add, remove and schedule more in the admin. */
function seedDrivers() {
  const zones = ZONES.slice(0, 9);
  return zones.flatMap((z, i) =>
    [0, 1].map((k) => {
      const n = i * 2 + k;
      return {
        id: `d-${String(n + 1).padStart(3, "0")}`,
        name: `${FIRST[n]} ${LAST[(n * 5) % LAST.length]}`, // 18 distinct names
        phone: `+91 98${String(45000000 + n * 7919).slice(0, 8)}`,
        vehicle: VEHICLES[n % VEHICLES.length],
        zone: z.id,
        onShift: true,
        createdAt: new Date().toISOString(),
      };
    }),
  );
}
