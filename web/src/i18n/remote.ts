// Languages from the server's --locales folder (B6 delivery 3b). On start
// the GUI asks GET /api/locales which languages this instance offers: the
// built-in ones (user_provided when an outside file overrides some of their
// keys) and the user-provided ones. A language with user_provided is
// fetched (GET /api/locales/{code}: its gui section, already merged over
// the built-in text and English on the server) and laid over the bundled
// catalogs. Every failure keeps the bundled catalogs and never blocks the
// app. Values stay plain strings: nothing here parses markup, and the GUI
// renders them as React text.
import { BUILTIN, CATALOGS, pickLanguage, type CatalogFile, type CatalogValue, type LangInfo } from './core';

export type FetchFn = (input: string, init?: RequestInit) => Promise<Response>;

/** One entry of GET /api/locales (docs/api.md "Languages"). */
export interface RemoteLanguage {
  code: string;
  name: string;
  english_name: string;
  builtin: boolean;
  user_provided: boolean;
  completeness: number;
}

const CODE = /^[A-Za-z0-9]+(?:-[A-Za-z0-9]+)*$/;
const KEY = /^[a-z0-9]+(?:[._-][a-z0-9]+)*$/;
const PLURAL_CATEGORIES = new Set(['zero', 'one', 'two', 'few', 'many', 'other']);
const init: RequestInit = { headers: { Accept: 'application/json' } };

function isRemoteLanguage(x: unknown): x is RemoteLanguage {
  if (!x || typeof x !== 'object') return false;
  const l = x as Record<string, unknown>;
  return (
    typeof l.code === 'string' &&
    l.code.length <= 35 &&
    CODE.test(l.code) &&
    typeof l.name === 'string' &&
    typeof l.english_name === 'string' &&
    typeof l.builtin === 'boolean' &&
    typeof l.user_provided === 'boolean' &&
    typeof l.completeness === 'number'
  );
}

/** GET /api/locales; throws on an error status or an unexpected body. */
export async function fetchLocales(f: FetchFn): Promise<RemoteLanguage[]> {
  const r = await f('/api/locales', init);
  if (!r.ok) throw new Error(`GET /api/locales: ${r.status}`);
  const body: unknown = await r.json();
  const list = body && typeof body === 'object' ? (body as { locales?: unknown }).locales : undefined;
  if (!Array.isArray(list)) throw new Error('GET /api/locales: no locales');
  return list.filter(isRemoteLanguage);
}

/** The well-formed entries of a gui section: strings, or plural objects with "other". */
export function cleanGui(gui: unknown): Record<string, CatalogValue> {
  const out: Record<string, CatalogValue> = {};
  if (!gui || typeof gui !== 'object') return out;
  for (const [k, v] of Object.entries(gui as Record<string, unknown>)) {
    if (!KEY.test(k)) continue;
    if (typeof v === 'string') {
      out[k] = v;
    } else if (v && typeof v === 'object' && !Array.isArray(v)) {
      const forms = Object.entries(v as Record<string, unknown>);
      if (forms.every(([c, s]) => PLURAL_CATEGORIES.has(c) && typeof s === 'string') && 'other' in v) {
        out[k] = Object.fromEntries(forms) as CatalogValue;
      }
    }
  }
  return out;
}

/** GET /api/locales/{code}: the language's merged gui section. */
export async function fetchCatalog(code: string, f: FetchFn): Promise<Record<string, CatalogValue>> {
  const r = await f(`/api/locales/${encodeURIComponent(code)}`, init);
  if (!r.ok) throw new Error(`GET /api/locales/${code}: ${r.status}`);
  const body: unknown = await r.json();
  if (!body || typeof body !== 'object' || typeof (body as { gui?: unknown }).gui !== 'object') {
    throw new Error(`GET /api/locales/${code}: no gui`);
  }
  return cleanGui((body as { gui: unknown }).gui);
}

/**
 * The menu's languages: the built-in ones in their order, with the
 * server's user_provided flag (an override) and completeness, then the
 * server's user-provided languages.
 */
export function mergeLanguages(builtin: readonly LangInfo[], remote: readonly RemoteLanguage[]): LangInfo[] {
  const byCode = new Map(remote.map((r) => [r.code, r]));
  const out = builtin.map((b) => {
    const r = byCode.get(b.code);
    return r ? { ...b, userProvided: r.user_provided, completeness: r.completeness } : b;
  });
  for (const r of remote) {
    if (r.builtin || !r.user_provided || out.some((l) => l.code === r.code)) continue;
    out.push({
      code: r.code,
      name: r.name || r.code,
      englishName: r.english_name || r.code,
      builtin: false,
      userProvided: true,
      completeness: r.completeness,
    });
  }
  return out;
}

/** The catalog entry for a user-provided language (or a built-in one's overrides), or null on failure. */
export async function loadLanguage(lang: LangInfo, f: FetchFn): Promise<CatalogFile | null> {
  try {
    const gui = await fetchCatalog(lang.code, f);
    return { meta: { code: lang.code, name: lang.name, english_name: lang.englishName, translator: '' }, gui };
  } catch (err) {
    console.warn(`language ${lang.code}: keeping the built-in text`, err);
    return null;
  }
}

export interface RemoteStart {
  languages: LangInfo[];
  lang: string;
  catalogs: Record<string, CatalogFile>;
}

/**
 * What the GUI starts in once the server answered: the offered languages,
 * the language to use (the stored choice while offered and loadable, else
 * the browser's) and the catalogs with its overlay. null when the list
 * can't be had: the bundled catalogs stay. Stores nothing.
 */
export async function startRemote(o: { stored: string | null; browser: readonly string[]; fetch: FetchFn }): Promise<RemoteStart | null> {
  let remote: RemoteLanguage[];
  try {
    remote = await fetchLocales(o.fetch);
  } catch (err) {
    console.warn('languages: keeping the built-in ones', err);
    return null;
  }
  const languages = mergeLanguages(BUILTIN, remote);
  let lang = pickLanguage(o.stored, o.browser, languages.map((l) => l.code));
  let catalogs = CATALOGS;
  const info = languages.find((l) => l.code === lang);
  if (info?.userProvided) {
    const entry = await loadLanguage(info, o.fetch);
    if (entry) {
      catalogs = { ...CATALOGS, [lang]: entry };
    } else if (!info.builtin) {
      lang = pickLanguage(null, o.browser, BUILTIN.map((l) => l.code));
    }
  }
  return { languages, lang, catalogs };
}
