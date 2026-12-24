import { useEffect, useRef, useState } from "react";
import { createTrackStream } from "../../services/trackStream.js";
import { initialState, seed } from "./trackingState.js";
import { useSession } from "../auth/session.js";

// useOrderTracking opens the authenticated live stream for one order once the
// REST order is known, and closes it on unmount or when the order changes.
// Returns the reducer state and the connection phase.
// tokenSource (optional) returns {token, expiresAt} for a specific actor, used
// by the guided showcase to watch as a demo customer without signing the tab
// in as that customer; a 401 then ends only that stream, never the session.
export function useOrderTracking(orderId, initialOrder, enabled = true, tokenSource = null) {
  const [state, setState] = useState(() => (initialOrder ? seed(initialState(), initialOrder) : initialState()));
  const [conn, setConn] = useState({ phase: "idle" });
  const seedRef = useRef(initialOrder);
  seedRef.current = initialOrder;
  const haveSeed = !!initialOrder;
  const sourceRef = useRef(tokenSource);
  sourceRef.current = tokenSource;
  const custom = !!tokenSource;

  useEffect(() => {
    if (!enabled || !orderId || !haveSeed) return undefined;
    const stream = createTrackStream({
      orderId,
      initialOrder: seedRef.current,
      getToken: () => {
        if (sourceRef.current) return sourceRef.current();
        const s = useSession.getState().session;
        return s ? { token: s.token, expiresAt: s.expiresAt } : null;
      },
      onState: setState,
      onConn: setConn,
      onUnauthorized: () => {
        if (!custom) useSession.getState().signOut("unauthorized");
      },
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
  }, [orderId, enabled, haveSeed, custom]);

  return { state, conn };
}
