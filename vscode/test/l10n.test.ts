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
import * as os from 'node:os';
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

/**
 * multiWord: at least two words outside placeholders, fixed spans and the
 * product name, so an identical translation means a forgotten one.
 */
function multiWord(s: string): boolean {
  const rest = s.replace(/Peeling Machine/g, ' ').replace(/`[^`]+`/g, ' ').replace(/\(command:[^)]+\)/g, ' ').replace(/\{\d+\}/g, ' ');
  return (rest.match(/\p{L}+/gu) ?? []).length >= 2;
}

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
          if (multiWord(en[k])) expect(tr[k], k).not.toBe(en[k]);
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

/**
 * collectMessages finds every l10n.t( call in the .ts files under dir (not
 * dir/test) and decodes its first argument, which must be a string literal
 * ('…', "…", or `…` without ${…}): anything else can't be collected, so it
 * is a problem (file:line).
 */
function collectMessages(dir: string): { messages: Set<string>; problems: string[] } {
  const messages = new Set<string>();
  const problems: string[] = [];
  const walk = (d: string) => {
    for (const e of fs.readdirSync(d, { withFileTypes: true })) {
      const p = path.join(d, e.name);
      if (e.isDirectory()) {
        if (!(d === dir && e.name === 'test')) walk(p);
      } else if (e.name.endsWith('.ts')) {
        scan(p);
      }
    }
  };
  const scan = (file: string) => {
    const text = fs.readFileSync(file, 'utf8');
    const call = /\bl10n\.t\(\s*/g;
    for (let m = call.exec(text); m; m = call.exec(text)) {
      const at = call.lastIndex;
      const lit = /^(?:'(?:[^'\\\n]|\\.)*'|"(?:[^"\\\n]|\\.)*"|`(?:[^`\\$]|\\.|\$(?!\{))*`)\s*[,)]/.exec(text.slice(at));
      if (!lit) {
        problems.push(`${path.relative(dir, file)}:${text.slice(0, at).split('\n').length}`);
        continue;
      }
      const raw = lit[0].replace(/\s*[,)]$/, '');
      // eslint-disable-next-line no-new-func
      messages.add(new Function(`return ${raw};`)() as string);
    }
  };
  walk(dir);
  return { messages, problems };
}

describe('l10n bundles', () => {
  const { messages, problems } = collectMessages(path.join(root, 'src'));

  it('refuses non-literal messages', () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'l10n-'));
    try {
      fs.writeFileSync(path.join(dir, 'a.ts'), "l10n.t(msg);\nl10n.t(`a ${b}`);\nvscode.l10n.t('it\\'s {0}', x);\nl10n.t(\"q\");\n");
      fs.mkdirSync(path.join(dir, 'test'));
      fs.writeFileSync(path.join(dir, 'test', 'b.ts'), "l10n.t('skipped');\n");
      const r = collectMessages(dir);
      expect(r.problems).toEqual(['a.ts:1', 'a.ts:2']);
      expect(sorted(r.messages)).toEqual(["it's {0}", 'q']);
    } finally {
      fs.rmSync(dir, { recursive: true });
    }
  });

  it('src messages are all literals', () => {
    expect(problems).toEqual([]);
    expect(messages.size).toBeGreaterThanOrEqual(40);
  });

  it('package.json points at ./l10n', () => {
    expect((readJson('package.json') as unknown as { l10n?: string }).l10n).toBe('./l10n');
  });

  for (const loc of LOCALES) {
    describe(loc, () => {
      const file = `l10n/bundle.l10n.${loc}.json`;
      const tr = fs.existsSync(path.join(root, file)) ? readJson(file) : {};

      it('has exactly the English messages', () => {
        expect(sorted(Object.keys(tr))).toEqual(sorted(messages));
      });

      it('keeps the placeholders and fixed spans', () => {
        for (const m of messages) {
          expect(placeholders(tr[m] ?? ''), m).toEqual(placeholders(m));
          expect(fixedSpans(tr[m] ?? ''), m).toEqual(fixedSpans(m));
        }
      });

      it('translates every multi-word message', () => {
        for (const m of messages) {
          expect(tr[m], m).toBeTruthy();
          if (multiWord(m)) expect(tr[m], m).not.toBe(m);
        }
      });

      it('records the hash of the current English text', () => {
        const src = readJson(`l10n/sources/${loc}.json`);
        const l10n = Object.fromEntries(Object.entries(src).filter(([k]) => k.startsWith('l10n:')));
        expect(l10n).toEqual(Object.fromEntries([...messages].map((m) => [`l10n:${m}`, hash(m)])));
      });
    });
  }
});
