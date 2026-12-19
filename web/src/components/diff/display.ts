// Display helpers for the diff view (B4): folding unchanged lines down to
// context, pairing lines for split view, and syntax colours for pretty JSON
// lines combined with word highlights. Pure.
import type { DiffLine, Op, Segment } from '../toolbox/diff';

export const CONTEXT = 2;

export type Item =
  | { kind: 'line'; line: DiffLine }
  | { kind: 'fold'; id: number; count: number; from: number; to: number; lines: DiffLine[] }; // from / to: A line numbers

// Keeps changed lines and CONTEXT lines around each; runs of more unchanged
// lines become a fold (ids are the index of the fold's first line, so an
// expanded fold stays expanded while the lines don't change).
export function foldLines(lines: DiffLine[], expanded: Set<number> = new Set(), context = CONTEXT): Item[] {
  const keep = new Array<boolean>(lines.length).fill(false);
  lines.forEach((l, i) => {
    if (l.op === 'same') return;
    for (let j = Math.max(0, i - context); j <= Math.min(lines.length - 1, i + context); j++) keep[j] = true;
  });
  const out: Item[] = [];
  for (let i = 0; i < lines.length; ) {
    if (keep[i]) {
      out.push({ kind: 'line', line: lines[i++] });
      continue;
    }
    let j = i;
    while (j < lines.length && !keep[j]) j++;
    const run = lines.slice(i, j);
    if (run.length === 1 || expanded.has(i)) run.forEach((line) => out.push({ kind: 'line', line }));
    else out.push({ kind: 'fold', id: i, count: run.length, from: run[0].a ?? 0, to: run[run.length - 1].a ?? 0, lines: run });
    i = j;
  }
  return out;
}

export interface SplitRow {
  a?: DiffLine; // undefined: padding on this side
  b?: DiffLine;
}

export type SplitItem = { kind: 'row'; row: SplitRow } | Extract<Item, { kind: 'fold' }>;

// Side-by-side rows: same lines on both sides; each run of removed lines is
// paired with the run of added lines after it, padded on the shorter side.
export function splitRows(items: Item[]): SplitItem[] {
  const out: SplitItem[] = [];
  for (let i = 0; i < items.length; ) {
    const it = items[i];
    if (it.kind === 'fold') {
      out.push(it);
      i++;
      continue;
    }
    if (it.line.op === 'same') {
      out.push({ kind: 'row', row: { a: it.line, b: it.line } });
      i++;
      continue;
    }
    const dels: DiffLine[] = [];
    const adds: DiffLine[] = [];
    while (i < items.length && items[i].kind === 'line' && (items[i] as { line: DiffLine }).line.op === 'del') dels.push((items[i++] as { line: DiffLine }).line);
    while (i < items.length && items[i].kind === 'line' && (items[i] as { line: DiffLine }).line.op === 'add') adds.push((items[i++] as { line: DiffLine }).line);
    for (let k = 0; k < Math.max(dels.length, adds.length); k++) out.push({ kind: 'row', row: { a: dels[k], b: adds[k] } });
  }
  return out;
}

// ---------- colouring ----------

export type Tone = 'k' | 's' | 'n' | 'p' | ''; // key, string, number / bool / null, punctuation, plain

export interface Run {
  text: string;
  tone: Tone;
  hl?: Op; // part of a word change: 'del' or 'add'
}

// Tones for a line of JSON.stringify(_, null, 2) output.
export function jsonTones(line: string): Tone[] {
  const tones = new Array<Tone>(line.length).fill('');
  const re = /("(?:[^"\\]|\\.)*")(\s*:)?|(-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?|true|false|null)|([{}[\],:])/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(line))) {
    const fill = (from: number, len: number, t: Tone) => tones.fill(t, from, from + len);
    if (m[1]) {
      fill(m.index, m[1].length, m[2] ? 'k' : 's');
      if (m[2]) fill(m.index + m[1].length, m[2].length, 'p');
    } else if (m[3]) fill(m.index, m[3].length, 'n');
    else if (m[4]) fill(m.index, 1, 'p');
  }
  return tones;
}

// Splits a line into runs of the same tone and highlight. segments: the
// word diff of this line (its own side only).
export function lineRuns(text: string, json: boolean, segments?: Segment[]): Run[] {
  const tones = json ? jsonTones(text) : new Array<Tone>(text.length).fill('');
  const hl = new Array<Op | undefined>(text.length).fill(undefined);
  if (segments) {
    let pos = 0;
    for (const s of segments) {
      if (s.op !== 'same') hl.fill(s.op, pos, pos + s.text.length);
      pos += s.text.length;
    }
  }
  const runs: Run[] = [];
  for (let i = 0; i < text.length; i++) {
    const last = runs[runs.length - 1];
    if (last && last.tone === tones[i] && last.hl === hl[i]) last.text += text[i];
    else runs.push({ text: text[i], tone: tones[i], ...(hl[i] ? { hl: hl[i] } : {}) });
  }
  return runs;
}
