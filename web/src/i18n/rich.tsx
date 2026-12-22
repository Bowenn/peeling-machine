import { Fragment, type ReactNode } from 'react';

/**
 * Splits catalog text on {name} placeholders and puts parts[name] (any
 * React node: a <code>, a <kbd>, a link) in their place, so a sentence
 * with inline markup stays one translatable string. Text stays text: the
 * catalog never supplies markup. Placeholders without a part stay visible.
 */
export function rich(text: string, parts: Record<string, ReactNode>): ReactNode {
  const out: ReactNode[] = [];
  let last = 0;
  for (const m of text.matchAll(/\{([A-Za-z0-9_]+)\}/g)) {
    if (!(m[1] in parts)) continue;
    if (m.index > last) out.push(text.slice(last, m.index));
    out.push(<Fragment key={out.length}>{parts[m[1]]}</Fragment>);
    last = m.index + m[0].length;
  }
  if (last < text.length) out.push(text.slice(last));
  return out;
}
