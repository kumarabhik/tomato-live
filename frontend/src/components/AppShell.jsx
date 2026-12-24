import { useEffect, useState } from "react";
import { Link, NavLink, Outlet, useNavigate } from "react-router";
import { useQueryClient } from "@tanstack/react-query";
import { Menu, Moon, ShoppingBag, Sun, LogOut, UserRound, Repeat } from "lucide-react";
import { useSession, ROLE_HOME, ROLE_LABEL, demoIdentities } from "../features/auth/session.js";
import { useCart, cartCount } from "../features/customer/cart.js";
import { useTheme } from "../hooks/useTheme.js";
import { useLocationSession } from "../features/rider/locationSession.js";
import { Logo, Sheet, DemoFlag, fmtDateTime } from "./ui.jsx";

const NAV = {
  customer: [
    { to: "/customer", label: "Restaurants", end: true },
    { to: "/customer/orders", label: "Your orders" },
  ],
  restaurant: [{ to: "/kitchen", label: "Order queue" }],
  rider: [{ to: "/rider", label: "Shift" }],
  admin: [
    { to: "/ops", label: "Control tower", end: true },
    { to: "/ops/orders", label: "Orders" },
    { to: "/ops/riders", label: "Riders" },
    { to: "/ops/surge", label: "Surge & batching" },
    { to: "/ops/health", label: "System health" },
  ],
};

function navClass({ isActive }) {
  return `rounded-full px-3 py-2 text-sm font-medium transition-colors ${
    isActive ? "bg-surface-2 text-ink" : "text-muted hover:text-ink"
  }`;
}

// useSessionExpiry signs out exactly when the token expires, even if the user
// is idle on a page (the backend would start answering 401 then anyway).
function useSessionExpiry() {
  const session = useSession((s) => s.session);
  const signOut = useSession((s) => s.signOut);
  useEffect(() => {
    if (!session?.expiresAt) return undefined;
    const ms = Date.parse(session.expiresAt) - Date.now();
    if (ms <= 0) {
      signOut("expired");
      return undefined;
    }
    const t = setTimeout(() => signOut("expired"), Math.min(ms, 2 ** 31 - 1));
    return () => clearTimeout(t);
  }, [session, signOut]);
}

export function AppShell() {
  useSessionExpiry();
  const session = useSession((s) => s.session);
  const demo = useSession((s) => s.demo);
  const signOut = useSession((s) => s.signOut);
  const signInAsDemo = useSession((s) => s.signInAsDemo);
  const count = useCart(cartCount);
  const { resolved, toggle } = useTheme();
  const [open, setOpen] = useState(false);
  const navigate = useNavigate();
  const qc = useQueryClient();
  const links = session ? NAV[session.role] || [] : [];
  // Long navigations (operations) move into the menu below 1280 px so the
  // header never wraps or clips on tablets.
  const wide = links.length > 3;
  const bp = wide
    ? { nav: "xl:flex", menu: "xl:hidden", user: "xl:block", mobile: "xl:hidden" }
    : { nav: "md:flex", menu: "md:hidden", user: "md:block", mobile: "md:hidden" };

  function switchTo(identity) {
    qc.clear();
    useLocationSession.getState().reset();
    signInAsDemo(identity);
    setOpen(false);
    navigate(ROLE_HOME[identity.role]);
  }

  function doSignOut() {
    qc.clear();
    useLocationSession.getState().reset();
    signOut("signed_out");
    setOpen(false);
    navigate("/login");
  }

  return (
    <div className="flex min-h-dvh flex-col">
      <a href="#main" className="sr-only focus:not-sr-only focus:fixed focus:left-3 focus:top-3 focus:z-50 btn btn-dark">
        Skip to content
      </a>
      <header className="sticky top-0 z-30 border-b border-line bg-bg/90 backdrop-blur-sm">
        <div className="mx-auto flex h-16 max-w-6xl items-center gap-3 px-4 sm:px-6">
          <Link to="/" className="shrink-0 rounded-lg" aria-label="Tomato Live home">
            <Logo />
          </Link>
          {session?.source === "demo" && (
            <span className="hidden sm:inline-flex">
              <DemoFlag>Evaluator demo</DemoFlag>
            </span>
          )}
          <nav aria-label="Main" className={`ml-4 hidden items-center gap-1 ${bp.nav}`}>
            {links.map((l) => (
              <NavLink key={l.to} to={l.to} end={l.end} className={navClass}>
                {l.label}
              </NavLink>
            ))}
          </nav>
          <div className="ml-auto flex items-center gap-2">
            {session?.role === "customer" && (
              <Link to="/customer/checkout" className="btn btn-ghost btn-sm" aria-label={`Basket, ${count} item${count === 1 ? "" : "s"}`}>
                <ShoppingBag className="size-4" aria-hidden="true" />
                <span aria-hidden="true">{count}</span>
              </Link>
            )}
            <button type="button" className="btn btn-ghost btn-icon" onClick={toggle} aria-label={resolved === "dark" ? "Switch to light theme" : "Switch to dark theme"}>
              {resolved === "dark" ? <Sun className="size-4" aria-hidden="true" /> : <Moon className="size-4" aria-hidden="true" />}
            </button>
            {session ? (
              <button type="button" className="btn btn-ghost btn-sm" onClick={() => setOpen(true)} aria-haspopup="dialog">
                <Menu className={`size-4 ${bp.menu}`} aria-hidden="true" />
                <UserRound className={`hidden size-4 ${bp.user}`} aria-hidden="true" />
                <span className="hidden sm:inline">{ROLE_LABEL[session.role]}</span>
                <span className="sr-only sm:hidden">Account and menu</span>
              </button>
            ) : (
              <>
                <NavLink to="/showcase" className={(a) => `hidden sm:inline-flex ${navClass(a)}`}>Showcase</NavLink>
                <Link to="/login" className="btn btn-dark btn-sm">Sign in</Link>
              </>
            )}
          </div>
        </div>
      </header>

      {session && (
        <Sheet open={open} onOpenChange={setOpen} title="Account" description={session.source === "demo" ? "Signed in with a backend-issued demo token." : "Signed in with a password."}>
          <nav aria-label="Mobile" className={`grid gap-1 ${bp.mobile}`}>
            {links.map((l) => (
              <NavLink key={l.to} to={l.to} end={l.end} className={navClass} onClick={() => setOpen(false)}>
                {l.label}
              </NavLink>
            ))}
          </nav>
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 rounded-xl bg-surface-2 p-4 text-sm">
            <dt className="text-muted">Name</dt>
            <dd className="font-medium text-ink">{session.label}</dd>
            <dt className="text-muted">Role</dt>
            <dd className="text-ink">{ROLE_LABEL[session.role]}</dd>
            <dt className="text-muted">Actor id</dt>
            <dd className="truncate font-mono text-xs text-ink" title={session.actorId}>{session.actorId}</dd>
            <dt className="text-muted">Session ends</dt>
            <dd className="text-ink">{fmtDateTime(session.expiresAt)}</dd>
          </dl>
          {demo && demoIdentities(demo).length > 0 && (
            <section aria-labelledby="switch-title" className="grid gap-2">
              <div className="flex items-center justify-between">
                <h2 id="switch-title" className="text-sm font-semibold">Switch demo identity</h2>
                <DemoFlag />
              </div>
              <p className="text-xs text-muted">Each identity is a separate real token from the evaluator hook. The server checks it on every request.</p>
              <ul className="grid gap-1">
                {demoIdentities(demo).map((i) => (
                  <li key={i.id}>
                    <button
                      type="button"
                      className="flex w-full items-center justify-between rounded-lg px-3 py-2 text-left text-sm hover:bg-surface-2 disabled:opacity-60"
                      onClick={() => switchTo(i)}
                      disabled={i.id === session.actorId}
                      aria-current={i.id === session.actorId ? "true" : undefined}
                    >
                      <span>{i.label}</span>
                      <span className="text-xs text-muted">{i.id === session.actorId ? "current" : ROLE_LABEL[i.role]}</span>
                    </button>
                  </li>
                ))}
              </ul>
              <Link to="/demo" className="btn btn-ghost btn-sm" onClick={() => setOpen(false)}>
                <Repeat className="size-4" aria-hidden="true" /> New demo city
              </Link>
            </section>
          )}
          <Link to="/showcase" className="btn btn-ghost btn-sm" onClick={() => setOpen(false)}>Showcase and evidence</Link>
          <button type="button" className="btn btn-ghost mt-auto" onClick={doSignOut}>
            <LogOut className="size-4" aria-hidden="true" /> Sign out
          </button>
        </Sheet>
      )}

      <main id="main" className="mx-auto w-full max-w-6xl flex-1 px-4 py-8 sm:px-6">
        <Outlet />
      </main>
      <footer className="border-t border-line">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-2 px-4 py-5 text-xs text-muted sm:px-6">
          <span>Tomato Live · the backend is the source of truth for every order, payment and position shown here.</span>
          <nav aria-label="Footer" className="flex flex-wrap items-center gap-x-4 gap-y-1">
            <Link className="underline underline-offset-2 hover:text-ink" to="/showcase/journey">Guided journey</Link>
            <Link className="underline underline-offset-2 hover:text-ink" to="/showcase/engineering">Engineering evidence</Link>
            <Link className="underline underline-offset-2 hover:text-ink" to="/showcase/research">Research &amp; OSS</Link>
            <a className="underline underline-offset-2 hover:text-ink" href="/docs" target="_blank" rel="noreferrer">API docs</a>
          </nav>
        </div>
      </footer>
    </div>
  );
}
