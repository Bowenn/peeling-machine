// The GUI's translations (B6). The catalogs are the server's own files in
// internal/i18n/locales (one per language, "gui" section here, "pages" for
// the Go-rendered pairing pages), imported at build time like the shared
// query_cases.json. English is the only source: keys are typed from
// en.json, so t('no.such.key') doesn't compile, and a key another language
// lacks falls back to English. Values are plain text with {name}
// placeholders, rendered as React text only.
//
// Components call useT() (provider.tsx) so they re-render when the
// language changes; pure helpers that build display text during render may
// call the module-level t(), which follows the provider's language.
import en from '../../../internal/i18n/locales/en.json';
import es from '../../../internal/i18n/locales/es.json';
import ja from '../../../internal/i18n/locales/ja.json';
import ko from '../../../internal/i18n/locales/ko.json';
import zhCN from '../../../internal/i18n/locales/zh-CN.json';

export type PluralValue = Partial<Record<'zero' | 'one' | 'two' | 'few' | 'many', string>> & { other: string };
export type CatalogValue = string | PluralValue;

export interface CatalogFile {
  meta: { code: string; name: string; english_name: string; translator: string };
  gui: Record<string, CatalogValue>;
  pages?: Record<string, CatalogValue>;
  source?: Record<string, string>;
}

/** A key of the GUI catalog (en.json's "gui" section). */
export type Key = keyof typeof en.gui;
export type Params = Record<string, string | number>;

export interface LangInfo {
  code: string;
  name: string; // in the language itself
  englishName: string;
  builtin: boolean; // bundled with the GUI
  userProvided: boolean; // from the server's --locales folder (for a built-in language: overrides)
  completeness: number; // share of English keys translated, 0–1
}

// Built-in catalogs by code, in menu order.
export const CATALOGS: Record<string, CatalogFile> = {
  en: en as CatalogFile,
  'zh-CN': zhCN as CatalogFile,
  ja: ja as CatalogFile,
  ko: ko as CatalogFile,
  es: es as CatalogFile,
};

export const BUILTIN: LangInfo[] = Object.values(CATALOGS).map((c) => ({
  code: c.meta.code,
  name: c.meta.name,
  englishName: c.meta.english_name,
  builtin: true,
  userProvided: false,
  completeness: 1,
}));

/** The locale Intl formats a language in: Spanish is Latin American. */
export function intlLocale(lang: string): string {
  return lang === 'es' ? 'es-419' : lang;
}

const PLACEHOLDER = /\{([A-Za-z0-9_]+)\}/g;
const pluralRules = new Map<string, Intl.PluralRules>();

function pluralCategory(lang: string, n: number): string {
  let rules = pluralRules.get(lang);
  if (!rules) {
    try {
      rules = new Intl.PluralRules(intlLocale(lang));
    } catch {
      rules = new Intl.PluralRules('en');
    }
    pluralRules.set(lang, rules);
  }
  return rules.select(n);
}

/**
 * key's text in lang from catalogs: the language's value, else English's,
 * else the key. A plural value picks its form from params.n (Intl
 * plural rules), falling back to "other"; each {name} that params has is
 * replaced, others stay visible.
 */
export function translateIn(catalogs: Record<string, CatalogFile>, lang: string, key: string, params?: Params): string {
  let v = catalogs[lang]?.gui[key];
  let from = lang;
  if (v === undefined) {
    v = catalogs.en?.gui[key];
    from = 'en';
  }
  if (v === undefined) return key;
  let text: string;
  if (typeof v === 'string') {
    text = v;
  } else {
    const n = Number(params?.n);
    const cat = Number.isFinite(n) ? (pluralCategory(from, n) as keyof PluralValue) : 'other';
    text = v[cat] ?? v.other;
  }
  if (!params) return text;
  return text.replace(PLACEHOLDER, (m, name: string) => (name in params ? String(params[name]) : m));
}

let active: Record<string, CatalogFile> = CATALOGS;

/** The catalogs translate() and t() use: the bundled ones plus the server's overlays; set by the provider. */
export function setCatalogs(catalogs: Record<string, CatalogFile>): void {
  active = catalogs;
}

/** key's text in lang from the active catalogs (the built-in ones until the provider adds overlays). */
export function translate(lang: string, key: Key, params?: Params): string {
  return translateIn(active, lang, key, params);
}

let current = 'en';

/** key's text in the provider's language (English before it mounts). */
export function t(key: Key, params?: Params): string {
  return translate(current, key, params);
}

/** The language t() uses; set by the provider. */
export function setCurrent(lang: string): void {
  current = lang;
}

export function currentLang(): string {
  return current;
}

/**
 * The language to start in: the stored choice while it is still available,
 * else the first browser language that matches one (exactly, then by
 * Chinese script — Traditional falls to Simplified while no Traditional
 * catalog exists — then by base language), else English.
 */
export function pickLanguage(stored: string | null | undefined, browser: readonly string[], available: readonly string[]): string {
  const byLower = new Map(available.map((c) => [c.toLowerCase(), c]));
  if (stored && byLower.has(stored.toLowerCase())) return byLower.get(stored.toLowerCase())!;
  const hant = available.some((c) => isHant(c));
  for (const tag of browser) {
    const lower = tag.toLowerCase();
    if (byLower.has(lower)) return byLower.get(lower)!;
    const base = lower.split(/[-_]/)[0];
    if (base === 'zh') {
      const want = isHant(tag) && hant ? available.find(isHant) : available.find((c) => c.toLowerCase().startsWith('zh') && !isHant(c));
      if (want) return want;
      continue;
    }
    const sameBase = available.find((c) => c.toLowerCase().split(/[-_]/)[0] === base);
    if (sameBase) return sameBase;
  }
  return 'en';
}

function isHant(tag: string): boolean {
  const parts = tag.toLowerCase().split(/[-_]/);
  if (parts[0] !== 'zh') return false;
  if (parts.includes('hant')) return true;
  if (parts.includes('hans')) return false;
  return parts.some((p) => p === 'tw' || p === 'hk' || p === 'mo');
}

