import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { go, isAdmin, useRoute } from "./lib/route";
import { ADDRESSES, address, setAddress, useStore } from "./lib/store";
import { Home } from "./pages/Home";
import { RestaurantPage } from "./pages/Restaurant";
import { CheckoutPage } from "./pages/Checkout";
import { OrderPage } from "./pages/Order";
import { OrdersPage } from "./pages/Orders";
import { CreditsPage } from "./pages/Credits";
import { AdminRestaurants } from "./pages/admin/Restaurants";
import { AdminMenu } from "./pages/admin/Menu";
import { AdminDrivers } from "./pages/admin/Drivers";
import { AdminOrders } from "./pages/admin/Orders";
import { AdminLive } from "./pages/admin/Live";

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
      {admin ? <AdminHeader page={route.page} /> : route.page !== "home" && <Header />}
      <main className="flex-1">
        {route.page === "home" && <Home />}
        {route.page !== "home" && (
          <Wrap className="py-8">
            {route.page === "restaurant" && <RestaurantPage id={route.id} />}
            {route.page === "checkout" && <CheckoutPage />}
            {route.page === "order" && <OrderPage id={route.id} />}
            {route.page === "orders" && <OrdersPage />}
            {route.page === "credits" && <CreditsPage />}
            {route.page === "admin-restaurants" && <AdminRestaurants />}
            {route.page === "admin-menu" && <AdminMenu id={route.id} />}
            {route.page === "admin-drivers" && <AdminDrivers />}
            {route.page === "admin-orders" && <AdminOrders />}
            {route.page === "admin-live" && <AdminLive />}
          </Wrap>
        )}
      </main>
      <footer className="mt-16 bg-ink text-stone-400">
        <Wrap className="grid gap-8 py-10 text-sm sm:grid-cols-[1.4fr_1fr_1fr]">
          <div>
            <span className="flex items-center gap-2.5 text-xl font-extrabold text-white">
              <Logo size={30} /> BiteRush
            </span>
            <p className="mt-3 max-w-[40ch]">A fictional food-delivery brand, built to show Dispatch Engine: every order here is dispatched and tracked by it.</p>
          </div>
          <FooterCol title="BiteRush" links={[["Restaurants", "#/"], ["Your orders", "#/orders"], ["Partner with us", "#/admin/restaurants"]]} />
          <FooterCol title="About this demo" links={[["How it's built", "http://localhost:5173/#/docs"], ["Photo credits", "#/credits"]]} />
        </Wrap>
      </footer>
    </div>
  );
}

function FooterCol(props: { title: string; links: [string, string][] }) {
  return (
    <div>
      <div className="font-semibold text-white">{props.title}</div>
      <ul className="mt-3 space-y-2">
        {props.links.map(([label, href]) => (
          <li key={label}>
            <a href={href} className="hover:text-white">
              {label}
            </a>
          </li>
        ))}
      </ul>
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

/** Logo + wordmark. `onRed` for the red band, otherwise for white. */
export function Brand(props: { onRed?: boolean; suffix?: string; href?: string }) {
  return (
    <a href={props.href ?? "#/"} className="flex shrink-0 items-center gap-2.5">
      <Logo size={40} white={props.onRed} />
      <span className={`text-[26px] font-extrabold tracking-tight ${props.onRed ? "text-white" : "text-brand"}`}>BiteRush</span>
      {props.suffix && <span className="text-base font-medium text-stone-500">{props.suffix}</span>}
    </a>
  );
}

function AdminHeader(props: { page: string }) {
  const link = (href: string, label: string, on: boolean) => (
    <a href={href} className={`rounded-full px-4 py-2 text-[15px] font-medium ${on ? "bg-brand text-white" : "text-stone-600 hover:bg-mist"}`}>
      {label}
    </a>
  );
  return (
    <header className="border-b border-ink/8 bg-white">
      <Wrap className="flex flex-wrap items-center gap-x-8 gap-y-3 py-4">
        <Brand suffix="Admin" href="#/admin/restaurants" />
        <nav className="flex flex-wrap gap-1">
          {link("#/admin/restaurants", "Restaurants", props.page === "admin-restaurants" || props.page === "admin-menu")}
          {link("#/admin/drivers", "Delivery partners", props.page === "admin-drivers")}
          {link("#/admin/orders", "Orders", props.page === "admin-orders")}
          {link("#/admin/live", "Live ops", props.page === "admin-live")}
        </nav>
      </Wrap>
    </header>
  );
}

/** The white header used on every customer page except the landing band. */
function Header() {
  const [q, setQ] = useState("");
  return (
    <header className="sticky top-0 z-30 bg-white shadow-[0_8px_24px_rgba(0,0,0,.06)]">
      <Wrap className="flex h-[76px] items-center gap-6">
        <Brand />
        <span className="hidden h-7 w-px bg-ink/15 md:block" />
        <AddressPicker />
        <form
          onSubmit={(e) => {
            e.preventDefault();
            go(`#/?q=${encodeURIComponent(q)}`);
          }}
          className="ml-auto hidden w-[340px] items-center rounded-2xl bg-mist px-4 py-3 lg:flex"
        >
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search for restaurant and food" className="w-full bg-transparent text-[15px] outline-none placeholder:text-stone-500" />
          <SearchIcon />
        </form>
        <CartButton />
      </Wrap>
    </header>
  );
}

export function CartButton(props: { onRed?: boolean }) {
  const s = useStore();
  const items = s.cart.lines.reduce((n, l) => n + l.qty, 0);
  return (
    <nav className={`flex items-center gap-2 ${props.onRed ? "" : "ml-auto lg:ml-0"}`}>
      <a href="#/orders" className={`rounded-full px-4 py-2.5 text-[15px] font-semibold ${props.onRed ? "text-white hover:bg-white/10" : "text-ink hover:bg-mist"}`}>
        Orders
      </a>
      <a href="#/checkout" className="flex items-center gap-2.5 rounded-2xl bg-ink px-5 py-3 text-[15px] font-semibold text-white hover:bg-black">
        <BagIcon />
        Cart
        {items > 0 && <span className="min-w-6 rounded-full bg-sun px-1.5 text-center text-xs leading-6 font-bold text-ink">{items}</span>}
      </a>
    </nav>
  );
}

export function AddressPicker(props: { big?: boolean }) {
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
    <div ref={box} className={`relative min-w-0 ${props.big ? "" : "hidden md:block"}`}>
      <button
        onClick={() => setOpen((o) => !o)}
        className={
          props.big
            ? "flex h-[60px] w-full items-center gap-3 rounded-2xl bg-white px-5 text-left text-[16px] text-ink"
            : "flex max-w-[320px] items-center gap-2 text-left text-[15px]"
        }
      >
        <PinIcon />
        <span className="min-w-0 flex-1 truncate">
          <span className="font-bold">{a.label}</span> <span className="text-stone-500">{a.text}</span>
        </span>
        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" aria-hidden>
          <path d="M6 9l6 6 6-6" />
        </svg>
      </button>
      {open && (
        <div className="absolute top-[calc(100%+8px)] left-0 z-40 w-[340px] overflow-hidden rounded-2xl bg-white text-ink shadow-[0_16px_40px_rgba(0,0,0,.18)]">
          <div className="border-b border-ink/8 px-4 py-3 font-bold">Deliver to</div>
          {ADDRESSES.map((x) => (
            <button
              key={x.id}
              onClick={() => {
                setAddress(x.id);
                setOpen(false);
              }}
              className={`flex w-full items-start gap-3 px-4 py-3 text-left text-[15px] hover:bg-mist ${x.id === a.id ? "bg-red-50" : ""}`}
            >
              <span className={`mt-1.5 h-2.5 w-2.5 shrink-0 rounded-full ${x.id === a.id ? "bg-brand" : "border-2 border-stone-300"}`} />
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

/** BiteRush mark: a red bun with a bite taken out, on a rounded tile. */
export function Logo(props: { size?: number; white?: boolean }) {
  const id = useId();
  const s = props.size ?? 30;
  const [tile, bun] = props.white ? ["#ffffff", "#e0261b"] : ["#e0261b", "#ffffff"];
  return (
    <svg width={s} height={s} viewBox="0 0 32 32" aria-hidden>
      <defs>
        <mask id={id}>
          <rect width="32" height="32" fill="#fff" />
          <circle cx="23.5" cy="9.5" r="3.4" fill="#000" />
          <circle cx="25.8" cy="14.6" r="2.7" fill="#000" />
        </mask>
      </defs>
      <rect width="32" height="32" rx="9" fill={tile} />
      <circle cx="16" cy="16.5" r="9" fill={bun} mask={`url(#${id})`} />
      <circle cx="12.5" cy="14" r="1.3" fill="#ffc72c" />
      <circle cx="15.5" cy="19.5" r="1.3" fill="#ffc72c" />
    </svg>
  );
}

export function SearchIcon() {
  return (
    <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="#55555c" strokeWidth="2.2" strokeLinecap="round" aria-hidden>
      <circle cx="11" cy="11" r="7" />
      <path d="M20 20l-4-4" />
    </svg>
  );
}

function PinIcon() {
  return (
    <svg width="20" height="20" viewBox="0 0 24 24" aria-hidden className="shrink-0">
      <path d="M12 22s7-6.3 7-12a7 7 0 1 0-14 0c0 5.7 7 12 7 12z" fill="#e0261b" />
      <circle cx="12" cy="10" r="2.6" fill="#fff" />
    </svg>
  );
}

function BagIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinejoin="round" aria-hidden>
      <path d="M5 8h14l-1 12H6L5 8z" />
      <path d="M9 8V6a3 3 0 0 1 6 0v2" />
    </svg>
  );
}
