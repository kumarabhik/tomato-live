// Session store. Tokens live in sessionStorage (this tab only, cleared when the
// tab closes), never in URLs, cookies or localStorage. Roles shown in the UI
// always come from the backend: the login response's role, or the actor list
// the evaluator hook returned. There is no client-side role switch; switching
// "demo identity" swaps in another real backend-issued token.
import { create } from "zustand";
import { persist, createJSONStorage } from "zustand/middleware";
import { tokenExpiry, isExpired } from "../../services/jwt.js";

export const ROLE_HOME = {
  customer: "/customer",
  restaurant: "/kitchen",
  rider: "/rider",
  admin: "/ops",
};

export const ROLE_LABEL = {
  customer: "Customer",
  restaurant: "Restaurant",
  rider: "Rider",
  admin: "Operations",
};

export const useSession = create(
  persist(
    (set, get) => ({
      session: null, // {token, actorId, role, expiresAt, source: "password"|"demo", label}
      demo: null,    // {createdAt, near, city, identities: [{role, id, token, label, capacity?}]}
      notice: null,  // why the last session ended ("expired" | "signed_out" | "unauthorized")

      signInWithLogin(res, username) {
        set({
          session: { token: res.token, actorId: res.actor_id, role: res.role, expiresAt: res.expires_at, source: "password", label: username },
          notice: null,
        });
      },

      signInAsDemo(identity) {
        set({
          session: {
            token: identity.token, actorId: identity.id, role: identity.role,
            expiresAt: tokenExpiry(identity.token), source: "demo", label: identity.label,
          },
          notice: null,
        });
      },

      setDemo(demo) {
        set({ demo });
      },

      signOut(reason = "signed_out") {
        set({ session: null, notice: reason });
      },

      clearNotice() {
        set({ notice: null });
      },

      // valid returns the session if present and unexpired; an expired one is
      // dropped with notice "expired".
      valid(nowMs = Date.now()) {
        const s = get().session;
        if (!s) return null;
        if (isExpired(s.expiresAt, nowMs)) {
          set({ session: null, notice: "expired" });
          return null;
        }
        return s;
      },
    }),
    {
      name: "tl-session",
      storage: createJSONStorage(() => sessionStorage),
      partialize: (s) => ({ session: s.session, demo: s.demo }),
    },
  ),
);

export function demoIdentities(demo, role) {
  return (demo?.identities || []).filter((i) => !role || i.role === role);
}

// buildDemo turns the evaluator hook response into labelled identities.
export function buildDemo(res, near, city) {
  const ids = [];
  (res.customers || []).forEach((c, i) => ids.push({ role: "customer", id: c.id, token: c.token, label: `Demo customer ${i + 1}` }));
  (res.restaurants || []).forEach((r, i) => ids.push({ role: "restaurant", id: r.id, token: r.token, label: `Demo kitchen ${i + 1}` }));
  (res.riders || []).forEach((r, i) => ids.push({ role: "rider", id: r.id, token: r.token, label: `Demo rider ${i + 1}`, capacity: r.capacity }));
  return { createdAt: new Date().toISOString(), near, city, identities: ids };
}
