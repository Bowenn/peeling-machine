// A / B tags (B4): rows that are a side of the open diff get a small A or B
// tag in every view. App provides the ids; outside a diff nothing renders.
import { createContext, useContext } from 'react';

export const DiffTagsContext = createContext<{ a: number | null; b: number | null }>({ a: null, b: null });

export function DiffTag({ id, size = 14 }: { id: number; size?: number }) {
  const t = useContext(DiffTagsContext);
  const which = t.a === id ? 'A' : t.b === id ? 'B' : null;
  if (!which) return null;
  return (
    <span className={`df-abt ${which}`} style={size !== 14 ? { width: size, height: size, fontSize: size - 3 } : undefined} title={`Diff side ${which}`}>
      {which}
    </span>
  );
}
