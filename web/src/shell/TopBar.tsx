import type { ConnectionStatus } from "../live/useDemoSocket";

const STATUS = {
  connected: { dot: "bg-red-500", label: "Live" },
  connecting: { dot: "bg-amber-300", label: "Connecting" },
  disconnected: { dot: "bg-neutral-500", label: "Reconnecting" },
} satisfies Record<ConnectionStatus, { dot: string; label: string }>;

export function TopBar(props: {
  title: string;
  subtitle: string;
  status: ConnectionStatus;
  lastHeartbeat: Date | null;
}) {
  const s = STATUS[props.status];
  return (
    <header className="flex h-14 shrink-0 items-center justify-between border-b border-white/[0.08] bg-[#050505] px-5">
      <div>
        <h1 className="text-[15px] font-semibold text-neutral-50">{props.title}</h1>
        <p className="text-[12px] text-neutral-500">{props.subtitle}</p>
      </div>
      <div className="flex items-center gap-3 text-[12px]">
        <span className="flex items-center gap-1.5 rounded border border-white/10 px-2 py-1 text-neutral-300">
          <span className={`h-1.5 w-1.5 rounded-full ${s.dot} ${props.status === "connected" ? "animate-pulse" : ""}`} />
          {s.label}
          {props.status === "connected" && props.lastHeartbeat && (
            <span className="font-mono tabular-nums text-neutral-500">{props.lastHeartbeat.toLocaleTimeString("en-IN")}</span>
          )}
        </span>
      </div>
    </header>
  );
}
