import { useEffect, useState } from "react";

// useNow re-renders every `ms` with the local clock. Only used to tick
// displayed ages and countdowns that are anchored to server-provided values.
export function useNow(ms = 1000) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), ms);
    return () => clearInterval(t);
  }, [ms]);
  return now;
}
