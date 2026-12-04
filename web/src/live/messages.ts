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

/** Every online rider. coords = [lng0, lat0, lng1, lat1, ...].
 *  states, parallel to ids: "a" available, "o" offered a job, "j" on a job. */
export type RidersSnapshot = {
  t: number; // unix ms
  ids: string[];
  coords: number[];
  states: ("a" | "o" | "j")[];
};

export type Point = { lat: number; lng: number };

export type JobStatus =
  | "SEARCHING"
  | "OFFERED"
  | "ASSIGNED"
  | "AT_PICKUP"
  | "PICKED_UP"
  | "DELIVERED"
  | "CANCELLED"
  | "UNASSIGNED";

export type Job = {
  id: string;
  status: JobStatus;
  source: "api" | "console" | "simulator";
  pickup: Point & { name?: string; ref?: string }; // name/ref: the platform's details
  drop: Point & { name?: string; ref?: string };
  regionId: string;
  route?: { polyline: string; distanceM: number; durationS: number };
  riderId?: string;
  attempts: number;
  pickupEtaS?: number;
  createdAt: string;
  assignedAt?: string;
  pickedUpAt?: string;
  finishedAt?: string;
  history?: { status: JobStatus; detail: string; at: string }[];
};

export type JobStats = {
  createdLastMin: number;
  open: number;
  avgAssignSeconds: number | null;
  acceptanceRate: number | null;
  avgPickupEtaS: number | null;
  deliveredLast10m: number;
};

export type SimStatus = {
  running: number;
  target: number;
  seed: number;
  sent: number;
  reconnects: number;
  speed: number;
  jobsPerMinute: number;
  jobsCreated: number;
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
  jobs: JobStats | null;
  components: Component[] | null;
};

export type InstanceStatus = "running" | "paused" | "down";

export type DispatchInstance = {
  id: string;
  pid: number;
  status: InstanceStatus;
  partitions: number[] | null;
  epochs: Record<string, number> | null;
  openJobs: number;
  lastSeenMsAgo: number;
};

export type Zone = {
  id: string;
  partition: number;
  owner: string; // instance ID, "" if nobody
  ring: [number, number][];
};

export type ClusterEvent = { at: number; instance: string; kind: string; msg: string };

export type ClusterView = {
  instances: DispatchInstance[];
  zones: Zone[];
  events: ClusterEvent[];
};

export type ServerMessage =
  | { type: "hello"; data: Hello }
  | { type: "heartbeat"; data: Heartbeat }
  | { type: "riders"; data: RidersSnapshot }
  | { type: "stats"; data: Stats }
  | { type: "jobs"; data: { jobs: Job[] } }
  | { type: "cluster"; data: ClusterView };
