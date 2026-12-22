import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import { BUILTIN, intlLocale, pickLanguage, setCurrent, translate, type Key, type LangInfo, type Params } from './core';

export interface I18n {
  t: (key: Key, params?: Params) => string;
  lang: string;
  setLang: (code: string) => void;
  languages: LangInfo[];
  formatDate: (d: Date | number, opts?: Intl.DateTimeFormatOptions) => string;
  formatNumber: (n: number, opts?: Intl.NumberFormatOptions) => string;
}

/** The localStorage key of the user's language choice. */
export const LANG_KEY = 'pm.lang';

interface Store {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

function defaultStore(): Store | undefined {
  try {
    return typeof localStorage === 'undefined' ? undefined : localStorage;
  } catch {
    return undefined;
  }
}

function make(lang: string, setLang: (code: string) => void, languages: LangInfo[]): I18n {
  const locale = intlLocale(lang);
  return {
    t: (key, params) => translate(lang, key, params),
    lang,
    setLang,
    languages,
    formatDate: (d, opts) => new Intl.DateTimeFormat(locale, opts).format(d),
    formatNumber: (n, opts) => new Intl.NumberFormat(locale, opts).format(n),
  };
}

const english = make('en', () => {}, BUILTIN);
const Ctx = createContext<I18n | null>(null);

/**
 * Holds the GUI's language: pm.lang while it is still available, else the
 * browser's languages, else English. Nothing is stored until the user
 * picks a language, so a stored choice that went away (an outside language
 * removed) falls back quietly and is only replaced by the next pick.
 */
export function I18nProvider({
  children,
  storage = defaultStore(),
  browserLanguages = typeof navigator === 'undefined' ? [] : navigator.languages ?? [navigator.language],
}: {
  children: ReactNode;
  storage?: Store;
  browserLanguages?: readonly string[];
}) {
  const languages = BUILTIN;
  const [lang, setLangState] = useState(() => {
    let stored: string | null = null;
    try {
      stored = storage?.getItem(LANG_KEY) ?? null;
    } catch {
      stored = null;
    }
    const picked = pickLanguage(stored, browserLanguages, languages.map((l) => l.code));
    setCurrent(picked);
    return picked;
  });
  const setLang = useCallback(
    (code: string) => {
      if (!languages.some((l) => l.code === code)) return;
      try {
        storage?.setItem(LANG_KEY, code);
      } catch {
        // storage full or blocked: the choice lasts for this tab only
      }
      setCurrent(code);
      setLangState(code);
    },
    [storage, languages],
  );
  useEffect(() => {
    setCurrent(lang);
    if (typeof document !== 'undefined') document.documentElement.lang = lang;
  }, [lang]);
  const value = useMemo(() => make(lang, setLang, languages), [lang, setLang, languages]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

/** The active language and its t(); English outside a provider. */
export function useT(): I18n {
  return useContext(Ctx) ?? english;
}
