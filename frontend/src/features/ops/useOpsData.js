// Operations data hooks. Every list is bounded: the control tower reads at
// most MAX_PAGES pages and says when more exist, instead of looping forever.
import { useQuery } from "@tanstack/react-query";
import { adminMetrics, adminOverview, adminRiders, adminSurge, listOrders } from "../../services/api.js";
import { useSession } from "../auth/session.js";

async function pages(fetchPage, maxPages) {
  const items = [];
  let cursor;
  let last;
  for (let i = 0; i < maxPages; i += 1) {
    last = await fetchPage(cursor);
    items.push(...(last.orders || last.riders || []));
    cursor = last.next_cursor;
    if (!cursor) break;
  }
  return { items, more: !!cursor, asOf: last?.as_of, receivedAt: Date.now() };
}

export function useActiveOrders(cohort, { maxPages = 3, refetch = 5000 } = {}) {
  const { token } = useSession((s) => s.session);
  return useQuery({
    queryKey: ["ops", "active-orders", cohort || null],
    queryFn: ({ signal }) => pages((cursor) => listOrders(token, { active: true, limit: 100, cursor, cohort }, signal), maxPages),
    refetchInterval: refetch,
  });
}

export function useRiders(cohort, { maxPages = 5, refetch = 5000 } = {}) {
  const { token } = useSession((s) => s.session);
  return useQuery({
    queryKey: ["ops", "riders", cohort || null],
    queryFn: ({ signal }) => pages((cursor) => adminRiders(token, { limit: 200, cursor, cohort }, signal), maxPages),
    refetchInterval: refetch,
  });
}

export function useOverview(window, cohort, refetch = 10000) {
  const { token } = useSession((s) => s.session);
  return useQuery({
    queryKey: ["ops", "overview", window, cohort || null],
    queryFn: async ({ signal }) => ({ data: await adminOverview(token, { window, cohort }, signal), receivedAt: Date.now() }),
    refetchInterval: refetch,
  });
}

export function useSurge(refetch = 5000) {
  const { token } = useSession((s) => s.session);
  return useQuery({
    queryKey: ["ops", "surge"],
    queryFn: ({ signal }) => adminSurge(token, signal),
    refetchInterval: refetch,
  });
}

export function useMetrics(refetch = 15000) {
  const { token } = useSession((s) => s.session);
  return useQuery({
    queryKey: ["ops", "metrics"],
    queryFn: ({ signal }) => adminMetrics(token, signal),
    refetchInterval: refetch,
  });
}

export const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
