import type { ReactNode } from "react";
import type { Page } from "../lib/useHashRoute";

const NAV: { group: string; items: { page: Page; label: string; icon: ReactNode }[] }[] = [
  {
    group: "Operations",
    items: [
      { page: "live", label: "Live operations", icon: <MapIcon /> },
      { page: "system", label: "System", icon: <PulseIcon /> },
    ],
  },
  {
    group: "Platform",
    items: [
      { page: "partner", label: "Partner Console", icon: <KeyIcon /> },
      { page: "docs", label: "Docs", icon: <CodeIcon /> },
    ],
  },
];

export function Sidebar(props: { page: Page }) {
  return (
    <aside className="flex w-56 shrink-0 flex-col border-r border-white/8 bg-[#050505]">
      <div className="flex items-center gap-2.5 px-4 py-4">
        <Logo />
        <div className="leading-tight">
          <div className="text-[13px] font-semibold text-neutral-50">Dispatch Engine</div>
          <div className="text-[11px] text-neutral-500">Real-time dispatch API</div>
        </div>
      </div>

      <nav className="mt-2 flex flex-col gap-3 px-2">
        {NAV.map((g) => (
          <div key={g.group} className="flex flex-col gap-0.5">
            <div className="px-2.5 pb-1 text-[10px] uppercase tracking-[0.1em] text-neutral-600">{g.group}</div>
            {g.items.map((item) => {
              const active = item.page === props.page;
              return (
                <a
                  key={item.page}
                  href={`#/${item.page}`}
                  className={`flex items-center gap-2.5 rounded px-2.5 py-1.5 text-[13px] ${
                    active ? "bg-white/7 text-neutral-50" : "text-neutral-400 hover:bg-white/4 hover:text-neutral-200"
                  }`}
                >
                  <span className={active ? "text-red-400" : "text-neutral-500"}>{item.icon}</span>
                  {item.label}
                </a>
              );
            })}
          </div>
        ))}
      </nav>

      <div className="mt-auto border-t border-white/6 px-4 py-3 text-[11px] leading-relaxed text-neutral-500">
        <div className="flex justify-between">
          <span>Environment</span>
          <span className="text-neutral-300">Sandbox</span>
        </div>
        <div className="flex justify-between">
          <span>Service area</span>
          <span className="text-neutral-300">Bengaluru</span>
        </div>
        <div className="flex justify-between">
          <span>Version</span>
          <span className="font-mono text-neutral-300">v0.1</span>
        </div>
      </div>
    </aside>
  );
}

/** A hexagon — the H3 cells the city is divided into — with a rider dot. */
function Logo() {
  return (
    <svg width="26" height="26" viewBox="0 0 26 26" aria-hidden>
      <path d="M13 2 22.5 7.5v11L13 24 3.5 18.5v-11Z" fill="none" stroke="#ef4444" strokeWidth="1.6" />
      <circle cx="13" cy="13" r="3" fill="#ef4444" />
    </svg>
  );
}

function MapIcon() {
  return (
    <svg width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" aria-hidden>
      <path d="M1.5 3.5 5.5 2l5 1.5 4-1.5v10.5l-4 1.5-5-1.5-4 1.5Z" />
      <path d="M5.5 2v10.5M10.5 3.5V14" />
    </svg>
  );
}

function CodeIcon() {
  return (
    <svg width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" aria-hidden>
      <path d="m5.5 4-4 4 4 4M10.5 4l4 4-4 4" />
    </svg>
  );
}

function PulseIcon() {
  return (
    <svg width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" aria-hidden>
      <path d="M1 8h3l2-5 4 10 2-5h3" />
    </svg>
  );
}

function KeyIcon() {
  return (
    <svg width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" aria-hidden>
      <circle cx="5" cy="8" r="3" />
      <path d="M8 8h7M12.5 8v2.5M14.5 8v2" />
    </svg>
  );
}
