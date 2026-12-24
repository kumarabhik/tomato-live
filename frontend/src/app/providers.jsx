import { useEffect, useState } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { Toaster } from "sonner";
import { onUnauthorized } from "../services/api.js";
import { useSession } from "../features/auth/session.js";

export function makeQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        // Never retry client errors (401/403/404 are answers, not glitches).
        retry: (n, err) => (err?.status === 0 || err?.status >= 500) && n < 2,
        refetchOnWindowFocus: false,
        staleTime: 2000,
      },
      mutations: { retry: false },
    },
  });
}

export function AppProviders({ children, client }) {
  const [qc] = useState(() => client || makeQueryClient());
  useEffect(() => {
    // A 401 on a call made with the session's own token ends the session; the
    // guard then sends the user to sign in with an explanation. A 401 on
    // another demo actor's token (the guided showcase) affects only that call.
    onUnauthorized((_err, token) => {
      const s = useSession.getState().session;
      if (s && token && token !== s.token) return;
      useSession.getState().signOut("unauthorized");
      qc.clear();
    });
    return () => onUnauthorized(null);
  }, [qc]);
  return (
    <QueryClientProvider client={qc}>
      {children}
      <Toaster position="top-center" richColors closeButton />
    </QueryClientProvider>
  );
}
