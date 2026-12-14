import { useEffect, useLayoutEffect, useState } from 'react';

/**
 * Wall clock that re-renders every `intervalMs` while `active` (live heads grow at 1 Hz; the follow window at 4 fps).
 * Pass a fixed `frozenAt` to stop time (tests, screenshots, "SSE disconnected").
 */
export function useClock(intervalMs: number, active = true, frozenAt?: number): number {
  const [now, setNow] = useState(() => frozenAt ?? Date.now());
  useEffect(() => {
    if (frozenAt != null) {
      setNow(frozenAt);
      return;
    }
    if (!active) return;
    setNow(Date.now());
    const id = window.setInterval(() => setNow(Date.now()), intervalMs);
    return () => window.clearInterval(id);
  }, [intervalMs, active, frozenAt]);
  return now;
}

/**
 * Size of an element, kept current with ResizeObserver.
 * Returns a callback ref (works for elements that mount later), the size, and the element.
 */
export function useSize<T extends HTMLElement>(): [(el: T | null) => void, { width: number; height: number }, T | null] {
  const [el, setEl] = useState<T | null>(null);
  const [size, setSize] = useState({ width: 0, height: 0 });
  useLayoutEffect(() => {
    if (!el) return;
    const set = () => setSize((s) => (s.width === el.clientWidth && s.height === el.clientHeight ? s : { width: el.clientWidth, height: el.clientHeight }));
    set();
    const ro = new ResizeObserver(set);
    ro.observe(el);
    return () => ro.disconnect();
  }, [el]);
  return [setEl, size, el];
}

/** True while the media query matches (used for the 1200 px breakpoint). */
export function useMedia(query: string): boolean {
  const [m, setM] = useState(() => typeof matchMedia === 'function' && matchMedia(query).matches);
  useEffect(() => {
    const mq = matchMedia(query);
    const on = () => setM(mq.matches);
    on();
    mq.addEventListener('change', on);
    return () => mq.removeEventListener('change', on);
  }, [query]);
  return m;
}
