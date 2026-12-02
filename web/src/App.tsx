import { CityMap } from "./map/CityMap";
import { useDemoSocket, type ConnectionStatus } from "./live/useDemoSocket";

export function App() {
  const live = useDemoSocket();

  return (
    <div className="flex h-full flex-col bg-slate-50 text-slate-900">
      <header className="flex items-center justify-between border-b border-slate-200 bg-white px-4 py-2">
        <div>
          <h1 className="text-base font-semibold">Real-Time Delivery Dispatch Engine</h1>
          <p className="text-xs text-slate-500">Bengaluru · live demo</p>
        </div>
        <ConnectionBadge
          status={live.status}
          version={live.hello?.version}
          lastHeartbeat={live.lastHeartbeat}
        />
      </header>
      <main className="relative flex-1">
        <CityMap />
      </main>
    </div>
  );
}

const STATUS_STYLE: Record<ConnectionStatus, { dot: string; label: string }> = {
  connected: { dot: "bg-emerald-500", label: "Connected" },
  connecting: { dot: "bg-amber-400", label: "Connecting…" },
  disconnected: { dot: "bg-rose-500", label: "Disconnected — retrying" },
};

function ConnectionBadge(props: {
  status: ConnectionStatus;
  version?: string;
  lastHeartbeat: Date | null;
}) {
  const style = STATUS_STYLE[props.status];
  return (
    <div className="flex items-center gap-2 rounded-full border border-slate-200 px-3 py-1 text-xs">
      <span className={`h-2 w-2 rounded-full ${style.dot}`} />
      <span className="font-medium">{style.label}</span>
      {props.status === "connected" && props.version && (
        <span className="text-slate-500">demo-api {props.version}</span>
      )}
      {props.status === "connected" && props.lastHeartbeat && (
        <span className="tabular-nums text-slate-400">
          {props.lastHeartbeat.toLocaleTimeString()}
        </span>
      )}
    </div>
  );
}
