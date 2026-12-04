import { useState } from "react";
import { useRoute } from "./lib/route";
import { ADDRESSES, address, setAddress, useStore } from "./lib/store";
import { Home } from "./pages/Home";
import { RestaurantPage } from "./pages/Restaurant";
import { OrderPage } from "./pages/Order";
import { OrdersPage } from "./pages/Orders";

export function App() {
  const route = useRoute();
  return (
    <div className="flex min-h-screen flex-col">
      <Header />
      <main className="mx-auto w-full max-w-6xl flex-1 px-5 py-6">
        {route.page === "home" && <Home />}
        {route.page === "restaurant" && <RestaurantPage id={route.id} />}
        {route.page === "order" && <OrderPage id={route.id} />}
        {route.page === "orders" && <OrdersPage />}
      </main>
      <footer className="border-t border-stone-200 py-5 text-center text-xs text-stone-500">
        ForkFleet is a fictional demo brand. Deliveries are dispatched by{" "}
        <a href="http://localhost:5173/#/docs" className="font-medium text-stone-700 underline underline-offset-2">
          Dispatch Engine
        </a>
        .
      </footer>
    </div>
  );
}

function Header() {
  const s = useStore();
  const items = s.cart.lines.reduce((n, l) => n + l.qty, 0);
  return (
    <header className="sticky top-0 z-20 border-b border-stone-200 bg-white/95 backdrop-blur">
      <div className="mx-auto flex h-16 max-w-6xl items-center gap-6 px-5">
        <a href="#/" className="flex items-center gap-2">
          <Logo />
          <span className="text-xl font-extrabold tracking-tight">
            Fork<span className="text-brand">Fleet</span>
          </span>
        </a>
        <AddressPicker />
        <nav className="ml-auto flex items-center gap-5 text-sm font-medium">
          <a href="#/orders" className="text-stone-600 hover:text-ink">
            Orders
          </a>
          <a
            href={s.cart.restaurant ? `#/r/${s.cart.restaurant.id}` : "#/"}
            className="flex items-center gap-2 rounded-full bg-ink px-4 py-2 text-white hover:bg-stone-800"
          >
            Cart
            <span className="rounded-full bg-white px-1.5 text-xs font-bold text-ink">{items}</span>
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
        <span className="text-brand">●</span>
        <span>
          <span className="font-semibold">{a.label}</span> <span className="text-stone-500">{a.text}</span>
        </span>
        <span className="text-stone-400">▾</span>
      </button>
      {open && (
        <div className="absolute top-9 left-0 w-80 rounded-xl border border-stone-200 bg-white p-2 shadow-xl">
          <div className="px-2 py-1 text-xs font-semibold tracking-wide text-stone-500 uppercase">Deliver to</div>
          {ADDRESSES.map((x) => (
            <button
              key={x.id}
              onClick={() => {
                setAddress(x.id);
                setOpen(false);
              }}
              className={`block w-full rounded-lg px-2 py-2 text-left text-sm hover:bg-stone-50 ${x.id === a.id ? "bg-teal-50" : ""}`}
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

function Logo() {
  return (
    <svg width="30" height="30" viewBox="0 0 32 32" aria-hidden>
      <rect width="32" height="32" rx="9" fill="#0f766e" />
      <path d="M11 7v7a4 4 0 0 0 4 4v8M15 7v6M19 7v7a4 4 0 0 1-4 4" stroke="#fff" strokeWidth="2" fill="none" strokeLinecap="round" />
      <path d="M22 13h4M23 17h3M22 21h4" stroke="#facc15" strokeWidth="2" strokeLinecap="round" />
    </svg>
  );
}
