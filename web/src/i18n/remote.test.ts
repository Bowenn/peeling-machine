import { describe, expect, it } from 'vitest';
import { BUILTIN, CATALOGS, translateIn } from './core';
import {
  cleanGui,
  fetchCatalog,
  fetchLocales,
  loadLanguage,
  mergeLanguages,
  startRemote,
  type FetchFn,
  type RemoteLanguage,
} from './remote';

type Route = { status: number; body?: unknown } | 'reject';

/** A fetch that answers from routes and records what was asked. */
function fakeFetch(routes: Record<string, Route>): FetchFn & { asked: string[] } {
  const asked: string[] = [];
  const f = (async (url: string) => {
    asked.push(url);
    const r = routes[url];
    if (r === undefined) return new Response('not found', { status: 404 });
    if (r === 'reject') throw new TypeError('network down');
    return new Response(typeof r.body === 'string' ? r.body : JSON.stringify(r.body), { status: r.status });
  }) as FetchFn & { asked: string[] };
  f.asked = asked;
  return f;
}

const builtinRemote: RemoteLanguage[] = BUILTIN.map((l) => ({
  code: l.code,
  name: l.name,
  english_name: l.englishName,
  builtin: true,
  user_provided: false,
  completeness: 1,
}));

const vi: RemoteLanguage = { code: 'vi', name: 'Tiếng Việt', english_name: 'Vietnamese', builtin: false, user_provided: true, completeness: 0.42 };

function locales(...extra: RemoteLanguage[]): Route {
  return { status: 200, body: { locales: [...builtinRemote, ...extra] } };
}

function withJaOverride(list: RemoteLanguage[]): RemoteLanguage[] {
  return list.map((l) => (l.code === 'ja' ? { ...l, user_provided: true, completeness: 1 } : l));
}

const viGui = { ...CATALOGS.en.gui, 'toolbar.clear': 'Xóa' };

describe('mergeLanguages', () => {
  it('keeps the built-ins in order and appends user-provided languages', () => {
    const merged = mergeLanguages(BUILTIN, [...withJaOverride(builtinRemote), vi, { ...vi, code: 'xx', user_provided: false }]);
    expect(merged.map((l) => l.code)).toEqual(['en', 'zh-CN', 'ja', 'ko', 'es', 'vi']);
    const ja = merged.find((l) => l.code === 'ja')!;
    expect(ja).toMatchObject({ builtin: true, userProvided: true, name: '日本語' });
    expect(merged.find((l) => l.code === 'ko')).toMatchObject({ builtin: true, userProvided: false });
    expect(merged.at(-1)).toEqual({ code: 'vi', name: 'Tiếng Việt', englishName: 'Vietnamese', builtin: false, userProvided: true, completeness: 0.42 });
  });
});

describe('fetchLocales / fetchCatalog', () => {
  it('reads the list, skipping malformed entries', async () => {
    const f = fakeFetch({ '/api/locales': { status: 200, body: { locales: [vi, { code: 5 }, { ...vi, code: '<b>' }] } } });
    expect(await fetchLocales(f)).toEqual([vi]);
  });

  it('fails on an error status or a bad body', async () => {
    await expect(fetchLocales(fakeFetch({ '/api/locales': { status: 500 } }))).rejects.toThrow();
    await expect(fetchLocales(fakeFetch({ '/api/locales': { status: 200, body: 'nope' } }))).rejects.toThrow();
  });

  it('encodes the code into the path', async () => {
    const f = fakeFetch({ '/api/locales/zh-TW': { status: 200, body: { code: 'zh-TW', gui: {} } }, '/api/locales/a%2Fb': { status: 404 } });
    await fetchCatalog('zh-TW', f);
    await expect(fetchCatalog('a/b', f)).rejects.toThrow();
    expect(f.asked).toEqual(['/api/locales/zh-TW', '/api/locales/a%2Fb']);
  });

  it('keeps only well-formed values', () => {
    // Parsed JSON, so "__proto__" is an own key like any other.
    const gui = cleanGui(
      JSON.parse(
        '{"a.b": "text", "p.l": {"one": "{n} x", "other": "{n} xs"}, "num": 5, "no.other": {"one": "x"}, "bad.form": {"other": 5}, "__proto__": "x", "Bad Key": "x"}',
      ),
    );
    expect(Object.getPrototypeOf(gui)).toBe(Object.prototype);
    expect(Object.keys(gui).sort()).toEqual(['a.b', 'p.l']);
  });

  it('returns markup as plain text', () => {
    const gui = cleanGui({ 'toolbar.clear': '<b>x</b>' });
    const cats = { ...CATALOGS, vi: { meta: { code: 'vi', name: 'vi', english_name: 'vi', translator: '' }, gui } };
    expect(translateIn(cats, 'vi', 'toolbar.clear')).toBe('<b>x</b>');
  });
});

describe('startRemote', () => {
  it('switches to a stored user-provided language once it is listed', async () => {
    const f = fakeFetch({ '/api/locales': locales(vi), '/api/locales/vi': { status: 200, body: { code: 'vi', gui: viGui } } });
    const res = await startRemote({ stored: 'vi', browser: ['ja'], fetch: f });
    expect(res).not.toBeNull();
    expect(res!.lang).toBe('vi');
    expect(res!.languages.at(-1)?.code).toBe('vi');
    expect(translateIn(res!.catalogs, 'vi', 'toolbar.clear')).toBe('Xóa');
    expect(f.asked).toEqual(['/api/locales', '/api/locales/vi']);
    expect(CATALOGS.vi).toBeUndefined();
  });

  // Review Focus 4 (plan 3b): a stored language that went away falls back
  // to the browser's; nothing is written (startRemote has no storage).
  it('falls back to the browser when the stored language is gone', async () => {
    const f = fakeFetch({ '/api/locales': locales() });
    const res = await startRemote({ stored: 'vi', browser: ['ja-JP'], fetch: f });
    expect(res!.lang).toBe('ja');
    expect(f.asked).toEqual(['/api/locales']);
  });

  it('falls back to the browser when the stored language fails to load', async () => {
    const f = fakeFetch({ '/api/locales': locales(vi), '/api/locales/vi': { status: 500 } });
    const res = await startRemote({ stored: 'vi', browser: ['es-MX'], fetch: f });
    expect(res!.lang).toBe('es');
    expect(res!.catalogs).toBe(CATALOGS);
  });

  it('gives null when the list fails, so the bundled catalogs stay', async () => {
    expect(await startRemote({ stored: 'ja', browser: [], fetch: fakeFetch({ '/api/locales': { status: 500 } }) })).toBeNull();
    expect(await startRemote({ stored: 'ja', browser: [], fetch: fakeFetch({ '/api/locales': 'reject' }) })).toBeNull();
  });

  it('lays a built-in language overridden on the server over the bundled one', async () => {
    const jaGui = { ...CATALOGS.ja.gui, 'toolbar.clear': '全部消す' };
    const f = fakeFetch({ '/api/locales': { status: 200, body: { locales: withJaOverride(builtinRemote) } }, '/api/locales/ja': { status: 200, body: { code: 'ja', gui: jaGui } } });
    const res = await startRemote({ stored: 'ja', browser: [], fetch: f });
    expect(res!.lang).toBe('ja');
    expect(translateIn(res!.catalogs, 'ja', 'toolbar.clear')).toBe('全部消す');
    expect(translateIn(res!.catalogs, 'ja', 'toolbar.download-ca')).toBe(translateIn(CATALOGS, 'ja', 'toolbar.download-ca'));
    expect(CATALOGS.ja.gui['toolbar.clear']).not.toBe('全部消す');
  });

  it('keeps a built-in language whose overrides fail to load', async () => {
    const f = fakeFetch({ '/api/locales': { status: 200, body: { locales: withJaOverride(builtinRemote) } }, '/api/locales/ja': 'reject' });
    const res = await startRemote({ stored: 'ja', browser: [], fetch: f });
    expect(res!.lang).toBe('ja');
    expect(res!.catalogs).toBe(CATALOGS);
  });

  it('fetches nothing more for a built-in language without overrides', async () => {
    const f = fakeFetch({ '/api/locales': locales(vi) });
    const res = await startRemote({ stored: null, browser: ['ko'], fetch: f });
    expect(res!.lang).toBe('ko');
    expect(f.asked).toEqual(['/api/locales']);
  });
});

describe('loadLanguage', () => {
  const viInfo = mergeLanguages(BUILTIN, [vi]).at(-1)!;

  it('returns the catalog entry for the language', async () => {
    const entry = await loadLanguage(viInfo, fakeFetch({ '/api/locales/vi': { status: 200, body: { code: 'vi', gui: viGui } } }));
    expect(entry?.meta).toEqual({ code: 'vi', name: 'Tiếng Việt', english_name: 'Vietnamese', translator: '' });
    expect(entry?.gui['toolbar.clear']).toBe('Xóa');
  });

  it('gives null on failure', async () => {
    expect(await loadLanguage(viInfo, fakeFetch({ '/api/locales/vi': { status: 404 } }))).toBeNull();
    expect(await loadLanguage(viInfo, fakeFetch({ '/api/locales/vi': 'reject' }))).toBeNull();
  });
});
