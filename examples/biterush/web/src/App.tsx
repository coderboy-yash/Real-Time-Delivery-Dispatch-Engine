import { useId, useState } from "react";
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

export function App() {
  const route = useRoute();
  const admin = isAdmin(route);
  return (
    <div className="flex min-h-screen flex-col">
      <ModeBar admin={admin} />
      {admin ? <AdminHeader page={route.page} /> : <Header />}
      <main className="mx-auto w-full max-w-6xl flex-1 px-5 py-6">
        {route.page === "home" && <Home />}
        {route.page === "restaurant" && <RestaurantPage id={route.id} />}
        {route.page === "order" && <OrderPage id={route.id} />}
        {route.page === "orders" && <OrdersPage />}
        {route.page === "admin-restaurants" && <AdminRestaurants />}
        {route.page === "admin-menu" && <AdminMenu id={route.id} />}
        {route.page === "admin-drivers" && <AdminDrivers />}
        {route.page === "admin-orders" && <AdminOrders />}
      </main>
      <footer className="border-t border-amber-200 bg-sun/40 py-5 text-center text-xs text-stone-600">
        BiteRush is a fictional demo brand. Deliveries are dispatched by{" "}
        <a href="http://localhost:5173/#/docs" className="font-medium text-stone-700 underline underline-offset-2">
          Dispatch Engine
        </a>
        .
      </footer>
    </div>
  );
}

/** Demo switch between BiteRush's two front-ends. */
function ModeBar(props: { admin: boolean }) {
  const tab = (on: boolean) => `rounded-full px-3 py-1 font-semibold ${on ? "bg-white text-ink" : "text-stone-300 hover:text-white"}`;
  return (
    <div className="bg-ink text-xs">
      <div className="mx-auto flex h-9 max-w-6xl items-center gap-2 px-5">
        <span className="mr-2 text-stone-400">BiteRush demo ·</span>
        <a href="#/" className={tab(!props.admin)}>
          Customer UI
        </a>
        <a href="#/admin/restaurants" className={tab(props.admin)}>
          Admin — restaurants &amp; drivers
        </a>
        <span className="ml-auto text-stone-500">Deliveries by Dispatch Engine</span>
      </div>
    </div>
  );
}

function AdminHeader(props: { page: string }) {
  const link = (href: string, label: string, on: boolean) => (
    <a href={href} className={`border-b-[3px] px-1 py-5 text-sm font-semibold ${on ? "border-sun text-white" : "border-transparent text-red-100 hover:text-white"}`}>
      {label}
    </a>
  );
  return (
    <header className="bg-brand text-white shadow-sm">
      <div className="mx-auto flex max-w-6xl items-center gap-6 px-5">
        <span className="flex items-center gap-2 py-4">
          <Logo onRed />
          <span className="text-lg font-extrabold">
            Bite<span className="text-sun">Rush</span> <span className="font-medium text-red-100">Admin</span>
          </span>
        </span>
        <nav className="ml-4 flex gap-6">
          {link("#/admin/restaurants", "Restaurants", props.page === "admin-restaurants" || props.page === "admin-menu")}
          {link("#/admin/drivers", "Delivery partners", props.page === "admin-drivers")}
          {link("#/admin/orders", "Orders", props.page === "admin-orders")}
        </nav>
      </div>
    </header>
  );
}

function Header() {
  const s = useStore();
  const items = s.cart.lines.reduce((n, l) => n + l.qty, 0);
  return (
    <header className="sticky top-0 z-20 bg-brand text-white shadow-sm">
      <div className="mx-auto flex h-16 max-w-6xl items-center gap-6 px-5">
        <a href="#/" className="flex items-center gap-2">
          <Logo onRed />
          <span className="text-xl font-extrabold tracking-tight">
            Bite<span className="text-sun">Rush</span>
          </span>
        </a>
        <AddressPicker />
        <nav className="ml-auto flex items-center gap-5 text-sm font-medium">
          <a href="#/orders" className="text-red-50 hover:text-white">
            Orders
          </a>
          <a
            href={s.cart.restaurant ? `#/r/${s.cart.restaurant.id}` : "#/"}
            className="flex items-center gap-2 rounded-full bg-sun px-4 py-2 font-bold text-ink hover:bg-yellow-300"
          >
            Cart
            <span className="rounded-full bg-ink px-1.5 text-xs font-bold text-white">{items}</span>
          </a>
        </nav>
      </div>
    </header>
  );
}

function AddressPicker() {
  const s = useStore();
  const [open, setOpen] = useState(false);
  const a = address(s);
  return (
    <div className="relative">
      <button onClick={() => setOpen((o) => !o)} className="flex items-center gap-2 text-left text-sm">
        <span className="text-sun">●</span>
        <span>
          <span className="font-semibold">{a.label}</span> <span className="text-red-100">{a.text}</span>
        </span>
        <span className="text-red-200">▾</span>
      </button>
      {open && (
        <div className="absolute top-9 left-0 w-80 rounded-xl border border-amber-200 bg-white p-2 text-ink shadow-xl">
          <div className="px-2 py-1 text-xs font-semibold tracking-wide text-stone-500 uppercase">Deliver to</div>
          {ADDRESSES.map((x) => (
            <button
              key={x.id}
              onClick={() => {
                setAddress(x.id);
                setOpen(false);
              }}
              className={`block w-full rounded-lg px-2 py-2 text-left text-sm hover:bg-stone-50 ${x.id === a.id ? "bg-yellow-50" : ""}`}
            >
              <div className="font-semibold">{x.label}</div>
              <div className="text-stone-500">{x.text}</div>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

function Logo(props: { onRed?: boolean }) {
  const id = useId();
  // On the red header: a yellow tile with a red bun; elsewhere the reverse.
  const [tile, bun] = props.onRed ? ["#facc15", "#dc2626"] : ["#dc2626", "#facc15"];
  return (
    <svg width="30" height="30" viewBox="0 0 32 32" aria-hidden>
      <defs>
        <mask id={id}>
          <rect width="32" height="32" fill="#fff" />
          <circle cx="24.5" cy="10" r="3.2" fill="#000" />
          <circle cx="26.5" cy="14.8" r="2.6" fill="#000" />
        </mask>
      </defs>
      <rect width="32" height="32" rx="9" fill={tile} />
      <circle cx="18.5" cy="17" r="8.5" fill={bun} mask={`url(#${id})`} />
      <path d="M4 13h5M3 17h6M4 21h5" stroke={props.onRed ? "#7f1d1d" : "#fff"} strokeWidth="2" strokeLinecap="round" />
    </svg>
  );
}
