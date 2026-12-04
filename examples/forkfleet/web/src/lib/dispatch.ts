import "react";

// The ONLY Dispatch Engine code in ForkFleet's website: load its tracking
// widget. The map, the delivery partner and the ETA are Dispatch Engine's
// job — we just place <dispatch-tracking token="…"> where we want it.

const DISPATCH_ORIGIN = import.meta.env.VITE_DISPATCH_ORIGIN ?? "http://localhost:5173";

export function loadTrackingWidget() {
  const s = document.createElement("script");
  s.src = `${DISPATCH_ORIGIN}/embed/dispatch-tracking.js`;
  s.defer = true;
  document.head.appendChild(s);
}

declare module "react" {
  // eslint-disable-next-line @typescript-eslint/no-namespace
  namespace JSX {
    interface IntrinsicElements {
      "dispatch-tracking": DetailedHTMLProps<HTMLAttributes<HTMLElement>, HTMLElement> & { token: string; accent?: string };
    }
  }
}
