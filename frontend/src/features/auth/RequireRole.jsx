// Route guard. It decides only what to RENDER; the backend still authorizes
// every request with the token, so a tampered client gains nothing.
import { useEffect } from "react";
import { Link, Navigate, Outlet, useLocation } from "react-router";
import { useSession, ROLE_HOME, ROLE_LABEL } from "./session.js";
import { isExpired } from "../../services/jwt.js";

export function RequireRole({ roles }) {
  const location = useLocation();
  const session = useSession((s) => s.session);
  const signOut = useSession((s) => s.signOut);
  const expired = !!session && isExpired(session.expiresAt);

  useEffect(() => {
    if (expired) signOut("expired");
  }, [expired, signOut]);

  if (!session || expired) {
    return <Navigate to="/login" replace state={{ from: location.pathname }} />;
  }
  if (!roles.includes(session.role)) {
    return (
      <section className="mx-auto max-w-lg py-16 text-center" aria-labelledby="forbidden-title">
        <p className="eyebrow">Not available for this account</p>
        <h1 id="forbidden-title" className="display mt-2 text-3xl">
          This area is for {roles.map((r) => ROLE_LABEL[r]).join(" or ")} accounts
        </h1>
        <p className="mt-3 text-muted">
          You're signed in with a {ROLE_LABEL[session.role].toLowerCase()} account. The server would refuse these
          requests for your token as well.
        </p>
        <Link className="btn btn-primary mt-6" to={ROLE_HOME[session.role]}>
          Go to your home
        </Link>
      </section>
    );
  }
  return <Outlet />;
}
