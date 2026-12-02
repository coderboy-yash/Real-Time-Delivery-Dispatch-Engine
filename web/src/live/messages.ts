// Messages the demo-api sends over the WebSocket.
// Keep in sync with internal/demoapi (server.go, collector.go).

export type Hello = {
  service: string;
  version: string;
  startedAt: string; // RFC 3339
};

export type Heartbeat = {
  serverTime: string; // RFC 3339
};

/** Every online rider. coords = [lng0, lat0, lng1, lat1, ...]. */
export type RidersSnapshot = {
  t: number; // unix ms
  ids: string[];
  coords: number[];
};

export type SimStatus = {
  running: number;
  target: number;
  seed: number;
  sent: number;
  reconnects: number;
};

export type Component = {
  name: string;
  role: string;
  ok: boolean;
  latencyMs: number;
  error?: string;
};

export type Stats = {
  ridersOnline: number;
  regions: number;
  updatesPerSec: number | null;
  consumerLag: number | null;
  simulator: SimStatus | null;
  components: Component[] | null;
};

export type ServerMessage =
  | { type: "hello"; data: Hello }
  | { type: "heartbeat"; data: Heartbeat }
  | { type: "riders"; data: RidersSnapshot }
  | { type: "stats"; data: Stats };
