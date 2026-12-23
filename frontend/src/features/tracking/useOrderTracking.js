import { useEffect, useRef, useState } from "react";
import { createTrackStream } from "../../services/trackStream.js";
import { initialState, seed } from "./trackingState.js";
import { useSession } from "../auth/session.js";

// useOrderTracking opens the authenticated live stream for one order once the
// REST order is known, and closes it on unmount or when the order changes.
// Returns the reducer state and the connection phase.
export function useOrderTracking(orderId, initialOrder, enabled = true) {
  const [state, setState] = useState(() => (initialOrder ? seed(initialState(), initialOrder) : initialState()));
  const [conn, setConn] = useState({ phase: "idle" });
  const seedRef = useRef(initialOrder);
  seedRef.current = initialOrder;
  const haveSeed = !!initialOrder;

  useEffect(() => {
    if (!enabled || !orderId || !haveSeed) return undefined;
    const stream = createTrackStream({
      orderId,
      initialOrder: seedRef.current,
      getToken: () => {
        const s = useSession.getState().session;
        return s ? { token: s.token, expiresAt: s.expiresAt } : null;
      },
      onState: setState,
      onConn: setConn,
      onUnauthorized: () => useSession.getState().signOut("unauthorized"),
    });
    const online = () => stream.kick();
    const offline = () => stream.pause();
    window.addEventListener("online", online);
    window.addEventListener("offline", offline);
    return () => {
      window.removeEventListener("online", online);
      window.removeEventListener("offline", offline);
      stream.close();
    };
  }, [orderId, enabled, haveSeed]);

  return { state, conn };
}
