import { useEffect, useState, type ReactNode } from "react";
import { api, estimateBill, rupees, type Order } from "./lib/api";
import { CatalogContext, useCatalog, useCatalogLoader } from "./lib/catalog";
import { go, useRoute } from "./lib/route";
import { ADDRESSES, address, changeQty, clearCart, openCart, rememberOrder, setAddress, useStore } from "./lib/store";
import { Clock } from "./ui/Product";
import { Home } from "./pages/Home";
import { CategoryPage } from "./pages/Category";
import { SearchPage } from "./pages/Search";
import { OrderPage, OrdersPage } from "./pages/Order";
import { CreditsPage } from "./pages/Credits";
import { AdminLive } from "./pages/AdminLive";

export function Wrap(props: { children: ReactNode; className?: string }) {
  return <div className={`mx-auto w-full max-w-[1280px] px-4 sm:px-6 ${props.className ?? ""}`}>{props.children}</div>;
}

export function App() {
  const route = useRoute();
  const catalog = useCatalogLoader();
  const [pickAddress, setPickAddress] = useState(false);
  if (route.page === "admin-live") return <AdminLive />;
  return (
    <CatalogContext.Provider value={catalog}>
      <div className="flex min-h-screen flex-col">
        <Header onAddress={() => setPickAddress(true)} />
        <main className="flex-1 pb-16">
          {route.page === "home" && <Home onAddress={() => setPickAddress(true)} />}
          {route.page === "category" && <CategoryPage id={route.id} />}
          {route.page === "search" && <SearchPage q={route.q} />}
          {route.page === "order" && <OrderPage id={route.id} />}
          {route.page === "orders" && <OrdersPage />}
          {route.page === "credits" && <CreditsPage />}
        </main>
        <footer className="border-t border-line bg-mist">
          <Wrap className="flex flex-wrap items-center gap-x-6 gap-y-2 py-6 text-[13px] text-stone-500">
            <span className="font-extrabold text-ink">OrderNow</span>
            <span>A fictional 10-minute grocery app. Every order is dispatched and tracked by Dispatch Engine.</span>
            <a href="#/admin" className="ml-auto hover:text-ink">
              Admin · Live ops
            </a>
            <a href="#/credits" className="hover:text-ink">
              Photo credits
            </a>
            <a href="http://localhost:5173/#/docs/quotes" className="hover:text-ink">
              How dark stores work
            </a>
          </Wrap>
        </footer>
        {pickAddress && <AddressModal onClose={() => setPickAddress(false)} />}
        <CartDrawer onAddress={() => setPickAddress(true)} />
      </div>
    </CatalogContext.Provider>
  );
}

// ---- Header ---------------------------------------------------------------------

const HINTS = ["milk", "bread", "eggs", "chips", "curd", "paneer", "banana", "atta", "chocolate"];

function Header(props: { onAddress: () => void }) {
  const s = useStore();
  const a = address(s);
  const { data } = useCatalog();
  const [q, setQ] = useState("");
  const [hint, setHint] = useState(0);
  useEffect(() => {
    const t = window.setInterval(() => setHint((h) => (h + 1) % HINTS.length), 2200);
    return () => window.clearInterval(t);
  }, []);
  const count = s.cart.reduce((n, l) => n + l.qty, 0);
  const total = s.cart.reduce((n, l) => n + l.qty * l.product.price, 0);

  return (
    <header className="sticky top-0 z-40 border-b border-line bg-white">
      <div className="flex h-[86px] items-center">
        <a href="#/" className="flex h-full items-center border-r border-line px-6 sm:px-8">
          <Logo />
        </a>
        <button onClick={props.onAddress} className="hidden min-w-0 px-6 text-left md:block md:w-[300px]">
          <div className="text-[19px] font-extrabold">
            {data == null ? "Finding the fastest store…" : data.serviceable ? `Delivery in ${data.etaMin} minutes` : "Not serviceable yet"}
          </div>
          <div className="flex items-center gap-1 text-[13px] text-stone-600">
            <span className="truncate">
              <b className="text-ink">{a.label}</b> · {a.text}
            </span>
            <svg className="shrink-0" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" aria-hidden>
              <path d="M6 9l6 6 6-6" />
            </svg>
          </div>
        </button>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            go(`#/s?q=${encodeURIComponent(q.trim())}`);
          }}
          className="mx-4 flex h-12 flex-1 items-center gap-3 rounded-xl border border-line bg-mist px-4"
        >
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="#555" strokeWidth="2.4" strokeLinecap="round" aria-hidden>
            <circle cx="11" cy="11" r="7" />
            <path d="M20 20l-4-4" />
          </svg>
          <input
            value={q}
            onChange={(e) => {
              setQ(e.target.value);
              if (e.target.value.trim()) go(`#/s?q=${encodeURIComponent(e.target.value.trim())}`);
            }}
            placeholder={`Search "${HINTS[hint]}"`}
            className="w-full bg-transparent text-[15px] outline-none placeholder:text-stone-500"
          />
        </form>
        <a href="#/orders" className="hidden px-4 text-[16px] font-semibold text-stone-700 hover:text-ink lg:block">
          My orders
        </a>
        <button
          onClick={() => openCart(true)}
          className="mr-6 flex h-[52px] min-w-[120px] items-center gap-2.5 rounded-xl bg-brand px-4 text-left text-white hover:bg-brand-dark disabled:bg-stone-200"
        >
          <svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinejoin="round" aria-hidden>
            <path d="M3 4h2l2.5 11h11L21 7H7" />
            <circle cx="9.5" cy="19.5" r="1.5" />
            <circle cx="17.5" cy="19.5" r="1.5" />
          </svg>
          {count ? (
            <span className="leading-tight font-extrabold">
              <span className="block text-[13px]">
                {count} item{count > 1 ? "s" : ""}
              </span>
              <span className="block text-[14px]">{rupees(total)}</span>
            </span>
          ) : (
            <span className="font-extrabold">My Cart</span>
          )}
        </button>
      </div>
    </header>
  );
}

export function Logo() {
  return (
    <span className="flex items-baseline text-[30px] leading-none font-extrabold tracking-[-0.04em]">
      <span className="text-ink">order</span>
      <span className="ml-1 rounded-lg bg-sun px-1.5 pb-1 text-brand">now</span>
    </span>
  );
}

// ---- Address ------------------------------------------------------------------------

function AddressModal(props: { onClose: () => void }) {
  const s = useStore();
  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center bg-black/50 p-4 pt-24" onClick={props.onClose}>
      <div className="w-full max-w-[520px] overflow-hidden rounded-2xl bg-white" onClick={(e) => e.stopPropagation()}>
        <div className="flex items-center justify-between border-b border-line px-5 py-4">
          <h2 className="text-lg font-extrabold">Change location</h2>
          <button onClick={props.onClose} aria-label="Close" className="text-2xl leading-none text-stone-500">
            ×
          </button>
        </div>
        <ul className="max-h-[60vh] overflow-y-auto p-2">
          {ADDRESSES.map((a) => (
            <li key={a.id}>
              <button
                onClick={() => {
                  setAddress(a.id);
                  props.onClose();
                }}
                className={`flex w-full items-center gap-4 rounded-xl px-4 py-3.5 text-left hover:bg-mist ${a.id === s.addressId ? "bg-[#f0faf3]" : ""}`}
              >
                <span className={`flex h-10 w-10 shrink-0 items-center justify-center rounded-full ${a.id === s.addressId ? "bg-brand text-white" : "bg-mist text-stone-500"}`}>
                  <svg width="18" height="18" viewBox="0 0 24 24" fill="currentColor" aria-hidden>
                    <path d="M12 22s7-6.3 7-12a7 7 0 1 0-14 0c0 5.7 7 12 7 12zm0-9.5a2.5 2.5 0 1 1 0-5 2.5 2.5 0 0 1 0 5z" />
                  </svg>
                </span>
                <span>
                  <span className="block font-bold">{a.label}</span>
                  <span className="text-[14px] text-stone-500">{a.text}</span>
                </span>
              </button>
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
}

// ---- Cart drawer ----------------------------------------------------------------------

function CartDrawer(props: { onAddress: () => void }) {
  const s = useStore();
  const a = address(s);
  const { data } = useCatalog();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  if (!s.cartOpen) return null;
  const lines = s.cart.map((l) => ({ ...l.product, qty: l.qty }));
  const bill = estimateBill(lines);
  const count = lines.reduce((n, l) => n + l.qty, 0);

  const place = async () => {
    setBusy(true);
    setError(null);
    try {
      const order = await api<Order>("POST", "/api/orders", {
        items: s.cart.map((l) => ({ id: l.product.id, qty: l.qty })),
        address: { label: a.label, text: a.text, lat: a.lat, lng: a.lng },
      });
      rememberOrder(order.id);
      clearCart();
      openCart(false);
      go(`#/order/${order.id}`);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex justify-end bg-black/50" onClick={() => openCart(false)}>
      <aside className="flex h-full w-full max-w-[420px] flex-col bg-[#f5f7fd]" onClick={(e) => e.stopPropagation()}>
        <div className="flex items-center justify-between bg-white px-5 py-4">
          <h2 className="text-lg font-extrabold">My Cart</h2>
          <button onClick={() => openCart(false)} aria-label="Close" className="text-2xl leading-none text-stone-500">
            ×
          </button>
        </div>

        {lines.length === 0 ? (
          <div className="flex flex-1 flex-col items-center justify-center p-8 text-center">
            <img src="/photos/banana.jpg" alt="" className="h-36 w-36 rounded-full object-cover" />
            <h3 className="mt-5 text-lg font-extrabold">You don't have any items in your cart</h3>
            <p className="mt-1 text-sm text-stone-500">Your favourite items are just a click away</p>
            <button onClick={() => openCart(false)} className="mt-5 rounded-xl bg-brand px-5 py-2.5 font-bold text-white">
              Start shopping
            </button>
          </div>
        ) : (
          <>
            <div className="flex-1 space-y-3 overflow-y-auto p-3">
              <section className="rounded-2xl bg-white p-4">
                <div className="flex items-center gap-3">
                  <span className="flex h-11 w-11 items-center justify-center rounded-xl bg-mist text-brand">
                    <Clock />
                  </span>
                  <div>
                    <div className="font-extrabold">{data?.serviceable ? `Delivery in ${data.etaMin} minutes` : "Not deliverable here"}</div>
                    <div className="text-[13px] text-stone-500">
                      Shipment of {count} item{count > 1 ? "s" : ""}
                    </div>
                  </div>
                </div>
                <ul className="mt-4 space-y-4">
                  {s.cart.map((l) => (
                    <li key={l.product.id} className="flex items-center gap-3">
                      <img src={l.product.photo} alt="" className="h-[70px] w-[70px] shrink-0 rounded-xl border border-line object-cover" />
                      <div className="min-w-0 flex-1">
                        <div className="line-clamp-2 text-[14px] leading-5 font-medium">{l.product.name}</div>
                        <div className="text-[12px] text-stone-500">{l.product.unit}</div>
                        <div className="mt-0.5 text-[14px] font-extrabold">
                          {rupees(l.product.price)} {l.product.mrp > l.product.price && <span className="text-[12px] font-medium text-stone-400 line-through">{rupees(l.product.mrp)}</span>}
                        </div>
                      </div>
                      <div className="flex h-9 w-[76px] items-center justify-between rounded-lg bg-brand text-[14px] font-extrabold text-white">
                        <button onClick={() => changeQty(l.product, -1)} className="h-full px-2.5" aria-label="One less">
                          −
                        </button>
                        {l.qty}
                        <button onClick={() => changeQty(l.product, 1)} className="h-full px-2.5" aria-label="One more">
                          +
                        </button>
                      </div>
                    </li>
                  ))}
                </ul>
              </section>

              <section className="rounded-2xl bg-white p-4 text-[14px]">
                <h3 className="text-[15px] font-extrabold">Bill details</h3>
                <dl className="mt-3 space-y-2.5">
                  <Row
                    k="Items total"
                    v={
                      <>
                        {bill.saved > 0 && <span className="mr-1.5 rounded bg-[#eef4ff] px-1.5 py-0.5 text-[11px] font-bold text-[#256fef]">Saved {rupees(bill.saved)}</span>}
                        {bill.mrpTotal > bill.itemTotal && <span className="mr-1 text-stone-400 line-through">{rupees(bill.mrpTotal)}</span>}
                        {rupees(bill.itemTotal)}
                      </>
                    }
                  />
                  <Row k="Delivery charge" v={bill.deliveryFee ? rupees(bill.deliveryFee) : <><span className="mr-1 text-stone-400 line-through">₹25</span><span className="font-bold text-[#256fef]">FREE</span></>} />
                  <Row k="Handling charge" v={rupees(bill.handling)} />
                </dl>
                {bill.deliveryFee > 0 && (
                  <p className="mt-3 rounded-lg bg-[#fff7e0] px-3 py-2 text-[12px] font-semibold text-[#8a6100]">Add {rupees(bill.freeDeliveryAbove - bill.itemTotal)} more for free delivery</p>
                )}
                <div className="mt-3 flex justify-between border-t border-line pt-3 text-[16px] font-extrabold">
                  <span>Grand total</span>
                  <span>{rupees(bill.total)}</span>
                </div>
              </section>

              <section className="rounded-2xl bg-white p-4">
                <h3 className="text-[15px] font-extrabold">Cancellation policy</h3>
                <p className="mt-1 text-[13px] text-stone-500">You can cancel until your order is picked up. Pay on delivery — nothing is charged in this demo.</p>
              </section>
            </div>

            <div className="space-y-2 bg-white p-3 shadow-[0_-6px_20px_rgba(0,0,0,.06)]">
              <button onClick={props.onAddress} className="flex w-full items-center justify-between rounded-xl px-2 py-1 text-left text-[13px]">
                <span className="min-w-0 truncate">
                  Delivering to <b>{a.label}</b> · {a.text}
                </span>
                <span className="shrink-0 font-bold text-brand">Change</span>
              </button>
              {error && <p className="px-2 text-[13px] font-semibold text-[#d23a1a]">{error}</p>}
              <button
                disabled={busy || !data?.serviceable}
                onClick={place}
                className="flex h-[60px] w-full items-center justify-between rounded-xl bg-brand px-4 text-white hover:bg-brand-dark disabled:bg-stone-300"
              >
                <span className="text-left leading-tight">
                  <span className="block text-[15px] font-extrabold">{rupees(bill.total)}</span>
                  <span className="block text-[11px] font-semibold uppercase opacity-90">Total</span>
                </span>
                <span className="text-[17px] font-extrabold">{!data?.serviceable ? "Not deliverable here" : busy ? "Placing order…" : "Place order  ›"}</span>
              </button>
            </div>
          </>
        )}
      </aside>
    </div>
  );
}

function Row(props: { k: string; v: ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-3">
      <dt className="text-stone-600">{props.k}</dt>
      <dd className="font-semibold">{props.v}</dd>
    </div>
  );
}
