import { useState } from "react";
import { Link, Navigate, useLocation, useNavigate } from "react-router";
import { useMutation } from "@tanstack/react-query";
import { login } from "../../services/api.js";
import { useSession, ROLE_HOME } from "./session.js";
import { ErrorNote } from "../../components/ui.jsx";

const NOTICE = {
  expired: "Your session expired. Sign in again to continue.",
  unauthorized: "The server no longer accepts your session. Sign in again to continue.",
  signed_out: "You've signed out.",
};

export function LoginPage() {
  const session = useSession((s) => s.session);
  const notice = useSession((s) => s.notice);
  const signInWithLogin = useSession((s) => s.signInWithLogin);
  const navigate = useNavigate();
  const location = useLocation();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");

  const m = useMutation({
    mutationFn: () => login(username.trim(), password),
    onSuccess: (res) => {
      signInWithLogin(res, username.trim());
      setPassword("");
      const from = location.state?.from;
      navigate(from && from.startsWith(ROLE_HOME[res.role]) ? from : ROLE_HOME[res.role], { replace: true });
    },
  });

  if (session && !m.isSuccess) return <Navigate to={ROLE_HOME[session.role]} replace />;

  return (
    <section className="mx-auto grid max-w-md gap-6 py-6">
      <div>
        <p className="eyebrow">Operators</p>
        <h1 className="display mt-1 text-3xl">Sign in</h1>
        <p className="mt-2 text-sm text-muted">
          Password sign-in is for operations accounts. Customers, kitchens and riders on a demo server use{" "}
          <Link to="/demo" className="font-medium text-tomato-strong underline underline-offset-2">demo access</Link>.
        </p>
      </div>
      {notice && NOTICE[notice] && (
        <p role="status" className="rounded-xl border border-line bg-surface-2 px-4 py-3 text-sm text-ink">{NOTICE[notice]}</p>
      )}
      <form
        className="card grid gap-4 p-6"
        onSubmit={(e) => {
          e.preventDefault();
          if (!m.isPending) m.mutate();
        }}
      >
        <label className="field">
          <span>Username</span>
          <input className="input" name="username" autoComplete="username" required value={username} onChange={(e) => setUsername(e.target.value)} />
        </label>
        <label className="field">
          <span>Password</span>
          <input className="input" name="password" type="password" autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} />
        </label>
        <ErrorNote error={m.error} />
        <button type="submit" className="btn btn-dark" disabled={m.isPending}>
          {m.isPending ? "Signing in…" : "Sign in"}
        </button>
      </form>
    </section>
  );
}
