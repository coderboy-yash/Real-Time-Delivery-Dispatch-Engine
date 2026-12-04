// Partner Console session and calls to the public Jobs API (/v1).
//
// Sandbox shortcut: the console signs in with the app's SECRET key and keeps
// it in this tab's sessionStorage (gone when the tab closes). A production
// dashboard would use user accounts with sessions instead of handling
// secret keys in the browser.

const STORAGE = "dispatch.partner.session";

export type Session = { appId: string; appName: string; secretKey: string };

export type App = { id: string; name: string; kind: string; createdAt: string };
export type KeyInfo = { id: string; kind: "secret" | "publishable"; prefix: string; createdAt: string; revokedAt?: string };
export type NewKeys = { secretKey: string; publishableKey: string };

export function loadSession(): Session | null {
  try {
    const raw = sessionStorage.getItem(STORAGE);
    return raw ? (JSON.parse(raw) as Session) : null;
  } catch {
    return null;
  }
}

export function saveSession(s: Session | null) {
  if (s) sessionStorage.setItem(STORAGE, JSON.stringify(s));
  else sessionStorage.removeItem(STORAGE);
}

export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}

/** Calls the public API with the app's secret key, like a platform's server would. */
export async function api<T>(key: string | null, method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {};
  if (key) headers["Authorization"] = `Bearer ${key}`;
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const resp = await fetch(path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
  const text = await resp.text();
  let data: unknown = {};
  try {
    data = text ? JSON.parse(text) : {};
  } catch {
    data = { error: text.trim() }; // plain-text error from a proxy
  }
  if (!resp.ok) throw new ApiError(resp.status, (data as { error?: string }).error || `HTTP ${resp.status}`);
  return data as T;
}

// ---- Agents (/v1/agents) ------------------------------------------------------

export type Vehicle = "bicycle" | "bike" | "scooter" | "car";
export const VEHICLES: Vehicle[] = ["bike", "scooter", "bicycle", "car"];

export type AgentStatus = "offline" | "available" | "offered" | "on_job" | "deactivated";

export type Agent = {
  id: string;
  externalId?: string;
  name: string;
  phone?: string;
  vehicle: Vehicle;
  active: boolean;
  status: AgentStatus;
  position?: { lat: number; lng: number };
  token?: string; // only right after it is issued
  createdAt: string;
  deactivatedAt?: string;
};

export type AgentList = { agents: Agent[]; counts: Partial<Record<AgentStatus, number>> };

// ---- Simulated fleet (demo-api → simulator) -----------------------------------

export type AppFleet = {
  appId: string;
  appName: string;
  running: number;
  target: number;
  jobsPerMinute: number;
  jobsCreated: number;
  agents: number;
  error?: string;
};

// ---- Sites (/v1/sites) --------------------------------------------------------

export type Site = {
  id: string;
  externalId?: string;
  name: string;
  address?: string;
  location: { lat: number; lng: number };
  regionId: string;
  active: boolean;
  stats?: { jobsToday: number; openJobs: number };
  createdAt: string;
};
