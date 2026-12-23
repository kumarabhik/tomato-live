import { useEffect } from "react";
import { useSession } from "../auth/session.js";
import { useCart } from "./cart.js";

// useCustomer returns the signed-in customer session and binds the cart to it
// (switching demo identity never carries another customer's basket over).
export function useCustomer() {
  const session = useSession((s) => s.session);
  const demo = useSession((s) => s.demo);
  const ensureOwner = useCart((s) => s.ensureOwner);
  useEffect(() => {
    if (session?.role === "customer") ensureOwner(session.actorId);
  }, [session, ensureOwner]);
  return { session, demo };
}
