// Messages the demo-api sends over the WebSocket.
// Keep in sync with internal/demoapi/server.go.

export type Hello = {
  service: string;
  version: string;
  startedAt: string; // RFC 3339
};

export type Heartbeat = {
  serverTime: string; // RFC 3339
};

export type ServerMessage =
  | { type: "hello"; data: Hello }
  | { type: "heartbeat"; data: Heartbeat };
