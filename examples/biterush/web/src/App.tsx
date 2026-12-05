import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { isAdmin, useRoute } from "./lib/route";
import { ADDRESSES, address, setAddress, useStore } from "./lib/store";
import { Home } from "./pages/Home";
import { RestaurantPage } from "./pages/Restaurant";
import { OrderPage } from "./pages/Order";
import { OrdersPage } from "./pages/Orders";
import { AdminRestaurants } from "./pages/admin/Restaurants";
import { AdminMenu } from "./pages/admin/Menu";
import { AdminDrivers } from "./pages/admin/Drivers";
import { AdminOrders } from "./pages/admin/Orders";

/** Page content width; bands (header, hero, footer) run edge to edge. */
export function Wrap(props: { children: ReactNode; className?: string }) {
  return <div className={`mx-auto w-full max-w-[1200px] px-4 sm:px-6 ${props.className ?? ""}`}>{props.children}</div>;
}

export function App() {
  const route = useRoute();
  const admin = isAdmin(route);
  return (
    <div className="flex min-h-screen flex-col">
      <ModeBar admin={admin} />
      {admin ? <AdminHeader page={route.page} /> : <Header />}
      <main className="flex-1">
        {route.page === "home" && <Home />}
        {route.page !== "home" && (
          <Wrap className="py-8">
            {route.page === "restaurant" && <RestaurantPage id={route.id} />}
            {route.page === "order" && <OrderPage id={route.id} />}
            {route.page === "orders" && <OrdersPage />}
            {route.page === "admin-restaurants" && <AdminRestaurants />}
            {route.page === "admin-menu" && <AdminMenu id={route.id} />}
            {route.page === "admin-drivers" && <AdminDrivers />}
            {route.page === "admin-orders" && <AdminOrders />}
          </Wrap>
        )}
      </main>
      <footer className="bg-brand-dark text-red-100">
        <Wrap className="flex flex-wrap items-center gap-x-6 gap-y-2 py-6 text-sm">
          <span className="flex items-center gap-2 font-extrabold text-white">
            <Logo onRed size={24} /> BiteRush
          </span>
          <span>A fictional demo brand. Deliveries are dispatched and tracked by Dispatch Engine.</span>
          <a href="http://localhost:5173/#/docs" className="ml-auto font-medium text-white underline underline-offset-4">
            How it's built
          </a>
        </Wrap>
      </footer>
    </div>
  );
}

/** Demo switch between BiteRush's two front-ends. */
function ModeBar(props: { admin: boolean }) {
  const tab = (on: boolean) => `rounded-full px-3 py-1 font-medium ${on ? "bg-white text-ink" : "text-stone-300 hover:text-white"}`;
  return (
    <div className="bg-ink text-xs">
      <Wrap className="flex h-9 items-center gap-1.5">
        <span className="mr-2 hidden text-stone-400 sm:inline">Demo</span>
        <a href="#/" className={tab(!props.admin)}>
          Customer UI
        </a>
        <a href="#/admin/restaurants" className={tab(props.admin)}>
          Admin
        </a>
        <span className="ml-auto hidden text-stone-500 sm:inline">BiteRush runs on Dispatch Engine</span>
      </Wrap>
    </div>
  );
}

function Brand(props: { suffix?: string }) {
  return (
    <a href={props.suffix ? "#/admin/restaurants" : "#/"} className="flex shrink-0 items-center gap-2.5">
      <Logo onRed size={34} />
      <span className="text-2xl font-extrabold tracking-tight text-white">
        Bite<span className="text-sun">Rush</span>
        {props.suffix && <span className="ml-2 text-base font-medium text-red-100">{props.suffix}</span>}
      </span>
    </a>
  );
}

function AdminHeader(props: { page: string }) {
  const link = (href: string, label: string, on: boolean) => (
    <a href={href} className={`rounded-full px-4 py-2 text-sm font-medium ${on ? "bg-white text-brand" : "text-red-50 hover:bg-white/10"}`}>
      {label}
    </a>
  );
  return (
    <header className="bg-brand">
      <Wrap className="flex flex-wrap items-center gap-x-8 gap-y-3 py-4">
        <Brand suffix="Admin" />
        <nav className="flex flex-wrap gap-1">
          {link("#/admin/restaurants", "Restaurants", props.page === "admin-restaurants" || props.page === "admin-menu")}
          {link("#/admin/drivers", "Delivery partners", props.page === "admin-drivers")}
          {link("#/admin/orders", "Orders", props.page === "admin-orders")}
        </nav>
      </Wrap>
    </header>
  );
}

function Header() {
  const s = useStore();
  const items = s.cart.lines.reduce((n, l) => n + l.qty, 0);
  return (
    <header className="sticky top-0 z-30 bg-brand">
      <Wrap className="flex h-[68px] items-center gap-6">
        <Brand />
        <AddressPicker />
        <nav className="ml-auto flex items-center gap-2 text-sm font-medium">
          <a href="#/orders" className="rounded-full px-4 py-2 text-white hover:bg-white/10">
            Orders
          </a>
          <a
            href={s.cart.restaurant ? `#/r/${s.cart.restaurant.id}` : "#/"}
            className="flex items-center gap-2 rounded-full bg-sun py-2 pr-2 pl-4 font-bold text-ink hover:bg-yellow-300"
          >
            <BagIcon />
            Cart
            <span className="min-w-6 rounded-full bg-ink px-1.5 text-center text-xs leading-6 text-white">{items}</span>
          </a>
        </nav>
      </Wrap>
    </header>
  );
}

function AddressPicker() {
  const s = useStore();
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const a = address(s);
  useEffect(() => {
    const close = (e: MouseEvent) => box.current && !box.current.contains(e.target as Node) && setOpen(false);
    document.addEventListener("mousedown", close);
    return () => document.removeEventListener("mousedown", close);
  }, []);
  return (
    <div ref={box} className="relative hidden min-w-0 md:block">
      <button onClick={() => setOpen((o) => !o)} className="flex max-w-[360px] items-center gap-2 rounded-full bg-black/15 py-1.5 pr-3 pl-2 text-left text-sm text-white hover:bg-black/25">
        <PinIcon />
        <span className="truncate">
          <span className="font-bold">{a.label}</span> <span className="text-red-100">{a.text}</span>
        </span>
        <span className="text-red-200">▾</span>
      </button>
      {open && (
        <div className="absolute top-11 left-0 w-80 overflow-hidden rounded-2xl bg-paper text-ink shadow-[0_12px_30px_rgba(80,20,10,.25)]">
          <div className="border-b border-amber-100 px-4 py-2.5 text-sm font-bold">Deliver to</div>
          {ADDRESSES.map((x) => (
            <button
              key={x.id}
              onClick={() => {
                setAddress(x.id);
                setOpen(false);
              }}
              className={`flex w-full items-start gap-3 px-4 py-2.5 text-left text-sm hover:bg-amber-50 ${x.id === a.id ? "bg-amber-100/60" : ""}`}
            >
              <span className={`mt-1 h-2.5 w-2.5 shrink-0 rounded-full ${x.id === a.id ? "bg-brand" : "border-2 border-stone-300"}`} />
              <span>
                <span className="block font-semibold">{x.label}</span>
                <span className="text-stone-500">{x.text}</span>
              </span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

/** BiteRush mark: a bun with a bite out of it, moving fast. */
export function Logo(props: { onRed?: boolean; size?: number }) {
  const id = useId();
  const [tile, bun, lines] = props.onRed ? ["#ffc72c", "#d7261e", "#7f1d1d"] : ["#d7261e", "#ffc72c", "#ffffff"];
  const s = props.size ?? 30;
  return (
    <svg width={s} height={s} viewBox="0 0 32 32" aria-hidden>
      <defs>
        <mask id={id}>
          <rect width="32" height="32" fill="#fff" />
          <circle cx="24.5" cy="10" r="3.2" fill="#000" />
          <circle cx="26.5" cy="14.8" r="2.6" fill="#000" />
        </mask>
      </defs>
      <rect width="32" height="32" rx="9" fill={tile} />
      <circle cx="18.5" cy="17" r="8.5" fill={bun} mask={`url(#${id})`} />
      <path d="M4 13h5M3 17h6M4 21h5" stroke={lines} strokeWidth="2" strokeLinecap="round" />
    </svg>
  );
}

function PinIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 24 24" aria-hidden>
      <path d="M12 22s7-6.3 7-12a7 7 0 1 0-14 0c0 5.7 7 12 7 12z" fill="#ffc72c" />
      <circle cx="12" cy="10" r="2.6" fill="#d7261e" />
    </svg>
  );
}

function BagIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinejoin="round" aria-hidden>
      <path d="M5 8h14l-1 12H6L5 8z" />
      <path d="M9 8V6a3 3 0 0 1 6 0v2" />
    </svg>
  );
}
