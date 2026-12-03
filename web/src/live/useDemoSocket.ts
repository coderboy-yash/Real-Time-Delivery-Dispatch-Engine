import { useEffect, useState } from "react";
import type { ClusterView, Hello, Job, RidersSnapshot, ServerMessage, Stats } from "./messages";

export type ConnectionStatus = "connecting" | "connected" | "disconnected";

export type DemoSocketState = {
  status: ConnectionStatus;
  hello: Hello | null;
  lastHeartbeat: Date | null;
  riders: RidersSnapshot | null;
  stats: Stats | null;
  jobs: Job[];
  cluster: ClusterView | null;
};

const MIN_RETRY_MS = 500;
const MAX_RETRY_MS = 10_000;

/**
 * Keeps a WebSocket open to the demo-api and reconnects automatically.
 *
 * Reconnect waits double after each failure (0.5s, 1s, 2s ... max 10s), so a
 * stopped demo-api isn't hammered with connection attempts, and resets once a
 * connection succeeds.
 */
export function useDemoSocket(): DemoSocketState {
  const [state, setState] = useState<DemoSocketState>({
    status: "connecting",
    hello: null,
    lastHeartbeat: null,
    riders: null,
    stats: null,
    jobs: [],
    cluster: null,
  });

  useEffect(() => {
    let socket: WebSocket | null = null;
    let retryMs = MIN_RETRY_MS;
    let retryTimer: number | undefined;
    let stopped = false;

    const connect = () => {
      const scheme = window.location.protocol === "https:" ? "wss" : "ws";
      socket = new WebSocket(`${scheme}://${window.location.host}/ws`);
      setState((s) => ({ ...s, status: "connecting" }));

      socket.onopen = () => {
        retryMs = MIN_RETRY_MS;
        setState((s) => ({ ...s, status: "connected" }));
      };

      socket.onmessage = (event: MessageEvent<string>) => {
        const msg = JSON.parse(event.data) as ServerMessage;
        switch (msg.type) {
          case "hello":
            setState((s) => ({ ...s, hello: msg.data }));
            break;
          case "heartbeat":
            setState((s) => ({ ...s, lastHeartbeat: new Date(msg.data.serverTime) }));
            break;
          case "riders":
            setState((s) => ({ ...s, riders: msg.data }));
            break;
          case "stats":
            setState((s) => ({ ...s, stats: msg.data }));
            break;
          case "jobs":
            setState((s) => ({ ...s, jobs: msg.data.jobs }));
            break;
          case "cluster":
            setState((s) => ({ ...s, cluster: msg.data }));
            break;
        }
      };

      socket.onclose = () => {
        if (stopped) return;
        setState((s) => ({ ...s, status: "disconnected" }));
        retryTimer = window.setTimeout(connect, retryMs);
        retryMs = Math.min(retryMs * 2, MAX_RETRY_MS);
      };
    };

    connect();
    return () => {
      stopped = true;
      window.clearTimeout(retryTimer);
      socket?.close();
    };
  }, []);

  return state;
}
