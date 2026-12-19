import { describe, expect, it } from 'vitest';
import { diffText } from '../toolbox/diff';
import { foldLines, jsonTones, lineRuns, splitRows } from './display';

const lines = (n: number, prefix = 'l') => Array.from({ length: n }, (_, i) => `${prefix}${i + 1}`);

describe('foldLines', () => {
  it('keeps two lines of context and folds the rest', () => {
    const a = lines(20);
    const b = a.slice();
    b[9] = 'changed';
    const items = foldLines(diffText(a.join('\n'), b.join('\n')).lines);
    expect(items.map((i) => (i.kind === 'fold' ? `fold ${i.count} ${i.from}-${i.to}` : `${i.line.op} ${i.line.text}`))).toEqual([
      'fold 7 1-7',
      'same l8',
      'same l9',
      'del l10',
      'add changed',
      'same l11',
      'same l12',
      'fold 8 13-20',
    ]);
  });

  it('never folds a single line, and expands folds by id', () => {
    const a = lines(6);
    const b = a.slice();
    b[3] = 'x';
    const d = diffText(a.join('\n'), b.join('\n')).lines;
    expect(foldLines(d).filter((i) => i.kind === 'fold')).toHaveLength(0); // the fold would hold 1 line
    const a2 = lines(12);
    const b2 = a2.slice();
    b2[11] = 'x';
    const d2 = diffText(a2.join('\n'), b2.join('\n')).lines;
    const fold = foldLines(d2).find((i) => i.kind === 'fold')!;
    expect(fold).toMatchObject({ id: 0, count: 9 });
    expect(foldLines(d2, new Set([0])).every((i) => i.kind === 'line')).toBe(true);
  });

  it('shows everything when nothing changed', () => {
    expect(foldLines(diffText('a\nb', 'a\nb').lines, new Set(), 2)).toHaveLength(1);
    expect(foldLines(diffText('a\nb\nc\nd', 'a\nb\nc\nd').lines)[0]).toMatchObject({ kind: 'fold', count: 4 });
  });
});

describe('splitRows', () => {
  it('pairs removed with added lines and pads the shorter side', () => {
    const d = diffText('a\nb\nc\nz', 'a\nB\nz\nnew');
    const rows = splitRows(foldLines(d.lines, new Set(), 10));
    expect(rows.map((r) => (r.kind === 'row' ? [r.row.a?.text ?? '·', r.row.b?.text ?? '·'] : 'fold'))).toEqual([
      ['a', 'a'],
      ['b', 'B'],
      ['c', '·'],
      ['z', 'z'],
      ['·', 'new'],
    ]);
  });
});

describe('colouring', () => {
  it('tones a pretty JSON line', () => {
    const t = jsonTones('  "status": "shipped",');
    expect(t.slice(2, 10).every((x) => x === 'k')).toBe(true);
    expect(t[10]).toBe('p');
    expect(t.slice(12, 21).every((x) => x === 's')).toBe(true);
    expect(t[21]).toBe('p');
    expect(jsonTones('"qty": 2').slice(7)).toEqual(['n']);
  });

  it('combines tones with word highlights', () => {
    const d = diffText('"qty": 2', '"qty": 1');
    expect(lineRuns(d.lines[0].text, true, d.lines[0].segments)).toEqual([
      { text: '"qty"', tone: 'k' },
      { text: ':', tone: 'p' },
      { text: ' ', tone: '' },
      { text: '2', tone: 'n', hl: 'del' },
    ]);
    expect(lineRuns('plain', false)).toEqual([{ text: 'plain', tone: '' }]);
  });
});
