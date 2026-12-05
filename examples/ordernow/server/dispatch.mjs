// A minimal Dispatch Engine client — the few calls OrderNow's backend
// needs. (A published @dispatch-engine/node SDK will replace this file.)
//
// Runs on the SERVER only: it holds the secret key.

export class DispatchError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

export class Dispatch {
  constructor({ baseUrl, secretKey }) {
    this.baseUrl = baseUrl.replace(/\/$/, "");
    this.secretKey = secretKey;
  }

  async #call(method, path, body, headers = {}) {
    const res = await fetch(this.baseUrl + path, {
      method,
      headers: {
        ...(this.secretKey ? { Authorization: `Bearer ${this.secretKey}` } : {}),
        ...(body ? { "Content-Type": "application/json" } : {}),
        ...headers,
      },
      body: body ? JSON.stringify(body) : undefined,
      signal: AbortSignal.timeout(5000),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new DispatchError(res.status, data.error ?? `HTTP ${res.status}`);
    return data;
  }

  /** Sandbox sign-up: registers an app and returns its keys (shown once). */
  registerApp(name) {
    return this.#call("POST", "/v1/apps", { name, kind: "delivery" });
  }

  /** Create a delivery. Pickup and drop carry OUR details (restaurant name
   *  and ID, customer label): Dispatch Engine keeps no directory of them.
   *  The order ID is the idempotency key, so a retry never sends two riders. */
  createJob({ pickup, drop, orderId }) {
    return this.#call("POST", "/v1/jobs", { pickup, drop }, { "Idempotency-Key": orderId });
  }
  /** Login tokens for our drivers (their name and vehicle go inside). */
  driverTokens(drivers, ttlHours = 72) {
    return this.#call("POST", "/v1/agents/tokens", {
      agents: drivers.map((d) => ({ id: d.id, name: d.name, vehicle: d.vehicle })),
      ttlHours,
    });
  }
  /** Our drivers as Dispatch Engine sees them right now (online ones). */
  liveDrivers() {
    return this.#call("GET", "/v1/agents");
  }
  driverStatus(id) {
    return this.#call("GET", `/v1/agents/${encodeURIComponent(id)}`);
  }
  /** Dark stores: how soon could each of these pickups deliver to `drop`,
   *  with our riders, right now? Fastest deliverable first. */
  quotes(drop, pickups) {
    return this.#call("POST", "/v1/quotes", { drop, pickups }).then((r) => r.quotes);
  }
  listJobs() {
    return this.#call("GET", "/v1/jobs?limit=1");
  }
  getJob(id) {
    return this.#call("GET", `/v1/jobs/${id}`);
  }
  cancelJob(id) {
    return this.#call("POST", `/v1/jobs/${id}/cancel`, {});
  }
  /** A live-tracking link for the customer: Dispatch Engine renders the
   *  map, partner and ETA; our website only embeds <dispatch-tracking>. */
  createTrackingLink(jobId) {
    return this.#call("POST", `/v1/jobs/${jobId}/tracking`, {});
  }
}
