// The extension's translations stay complete and in step with English.
// English is the source: package.nls.json for the contribution text in
// package.json, and the literal first arguments of l10n.t(...) in src for
// the runtime messages. Every other language must have exactly the same
// entries, the same {0} placeholders and the same `code` spans / command
// links, and l10n/sources/<locale>.json must record, per entry, the hash of
// the English text it was translated from (the first 12 hex characters of
// SHA-256 over its UTF-8 bytes), so rewording English without translating
// again fails here.

import { createHash } from 'node:crypto';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { describe, expect, it } from 'vitest';

const root = path.resolve(__dirname, '..');
const LOCALES = ['zh-cn', 'ja', 'ko', 'es'] as const;

function hash(text: string): string {
  return createHash('sha256').update(text, 'utf8').digest('hex').slice(0, 12);
}

/** placeholders: the sorted, unique {n} of a message. */
function placeholders(s: string): string[] {
  return [...new Set(s.match(/\{\d+\}/g) ?? [])].sort();
}

/** fixedSpans: the `code` spans and (command:…) link targets, which translations keep as they are. */
function fixedSpans(s: string): string[] {
  return [...(s.match(/`[^`]+`/g) ?? []), ...(s.match(/\(command:[^)]+\)/g) ?? [])].sort();
}

function readJson(rel: string): Record<string, string> {
  return JSON.parse(fs.readFileSync(path.join(root, rel), 'utf8')) as Record<string, string>;
}

function nlsRefs(v: unknown, out: Set<string>): Set<string> {
  if (typeof v === 'string') {
    const m = /^%([^%]+)%$/.exec(v);
    if (m) out.add(m[1]);
  } else if (Array.isArray(v)) {
    v.forEach((x) => nlsRefs(x, out));
  } else if (v && typeof v === 'object') {
    Object.values(v).forEach((x) => nlsRefs(x, out));
  }
  return out;
}

const sorted = (xs: Iterable<string>) => [...xs].sort();

describe('package.nls', () => {
  const en = readJson('package.nls.json');

  it('every %key% resolves and every nls key is used', () => {
    const refs = nlsRefs(readJson('package.json'), new Set());
    expect(sorted(refs)).toEqual(sorted(Object.keys(en)));
    expect(refs.size).toBe(30);
  });

  for (const loc of LOCALES) {
    describe(loc, () => {
      const tr = readJson(`package.nls.${loc}.json`);

      it('has exactly the English keys', () => {
        expect(sorted(Object.keys(tr))).toEqual(sorted(Object.keys(en)));
      });

      it('keeps the placeholders and fixed spans', () => {
        for (const k of Object.keys(en)) {
          expect(placeholders(tr[k] ?? ''), k).toEqual(placeholders(en[k]));
          expect(fixedSpans(tr[k] ?? ''), k).toEqual(fixedSpans(en[k]));
        }
      });

      it('translates every multi-word value', () => {
        for (const k of Object.keys(en)) {
          expect(tr[k], k).toBeTruthy();
          if (/\s/.test(en[k])) expect(tr[k], k).not.toBe(en[k]);
        }
      });

      it('records the hash of the current English text', () => {
        const src = readJson(`l10n/sources/${loc}.json`);
        const nls = Object.fromEntries(Object.entries(src).filter(([k]) => k.startsWith('nls:')));
        expect(nls).toEqual(Object.fromEntries(Object.keys(en).map((k) => [`nls:${k}`, hash(en[k])])));
      });
    });
  }
});
