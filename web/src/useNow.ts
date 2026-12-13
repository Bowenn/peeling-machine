import { useEffect, useState } from 'react';

// Current time in ms, re-rendering every intervalMs while active (for live
// elapsed-time displays). Inactive: returns the time of the last render.
export function useNow(active: boolean, intervalMs = 500): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active) return;
    setNow(Date.now());
    const t = setInterval(() => setNow(Date.now()), intervalMs);
    return () => clearInterval(t);
  }, [active, intervalMs]);
  return now;
}
