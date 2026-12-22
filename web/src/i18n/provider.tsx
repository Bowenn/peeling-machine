import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { BUILTIN, CATALOGS, intlLocale, pickLanguage, setCatalogs, setCurrent, translateIn, type CatalogFile, type Key, type LangInfo, type Params } from './core';
import { loadLanguage, startRemote, type FetchFn } from './remote';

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

function make(lang: string, setLang: (code: string) => void, languages: LangInfo[], catalogs: Record<string, CatalogFile>): I18n {
  const locale = intlLocale(lang);
  return {
    t: (key, params) => translateIn(catalogs, lang, key, params),
    lang,
    setLang,
    languages,
    formatDate: (d, opts) => new Intl.DateTimeFormat(locale, opts).format(d),
    formatNumber: (n, opts) => new Intl.NumberFormat(locale, opts).format(n),
  };
}

const english = make('en', () => {}, BUILTIN, CATALOGS);

// The browser's fetch, bound once so the provider's effect doesn't re-run.
const browserFetch: FetchFn | null = typeof fetch === 'undefined' ? null : (input, init) => fetch(input, init);
const Ctx = createContext<I18n | null>(null);

/**
 * Holds the GUI's language: pm.lang while it is still available, else the
 * browser's languages, else English. Nothing is stored until the user
 * picks a language, so a stored choice that went away (an outside language
 * removed) falls back quietly and is only replaced by the next pick.
 *
 * On mount it asks the server for its languages (remote.ts): user-provided
 * ones join the menu, and the language in use is switched to the stored
 * choice once it is offered, with its overlay. fetch null turns that off
 * (tests); any failure keeps the bundled catalogs.
 */
export function I18nProvider({
  children,
  storage = defaultStore(),
  browserLanguages = typeof navigator === 'undefined' ? [] : navigator.languages ?? [navigator.language],
  fetch: fetchFn = browserFetch,
}: {
  children: ReactNode;
  storage?: Store;
  browserLanguages?: readonly string[];
  fetch?: FetchFn | null;
}) {
  const [languages, setLanguages] = useState<LangInfo[]>(BUILTIN);
  const [catalogs, setCatalogsState] = useState<Record<string, CatalogFile>>(CATALOGS);
  const readStored = (): string | null => {
    try {
      return storage?.getItem(LANG_KEY) ?? null;
    } catch {
      return null;
    }
  };
  const [lang, setLangState] = useState(() => {
    const picked = pickLanguage(readStored(), browserLanguages, BUILTIN.map((l) => l.code));
    setCurrent(picked);
    return picked;
  });
  // The latest values for callbacks that outlive a render.
  const latest = useRef({ languages, catalogs, storage, browserLanguages, picked: false, seq: 0 });
  latest.current.languages = languages;
  latest.current.catalogs = catalogs;
  latest.current.storage = storage;
  latest.current.browserLanguages = browserLanguages;

  const switchTo = useCallback((code: string, cats: Record<string, CatalogFile>) => {
    setCatalogs(cats);
    setCurrent(code);
    setCatalogsState(cats);
    setLangState(code);
  }, []);

  useEffect(() => {
    if (!fetchFn) return;
    let live = true;
    void startRemote({ stored: readStored(), browser: latest.current.browserLanguages, fetch: fetchFn }).then((res) => {
      if (!live || !res) return;
      setLanguages(res.languages);
      // A language the user picked meanwhile wins over the start choice.
      if (!latest.current.picked) switchTo(res.lang, res.catalogs);
    });
    return () => {
      live = false;
    };
    // readStored reads the storage prop through the closure; once per fetch is enough.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fetchFn, switchTo]);

  const setLang = useCallback(
    (code: string) => {
      const info = latest.current.languages.find((l) => l.code === code);
      if (!info) return;
      latest.current.picked = true;
      const seq = ++latest.current.seq;
      const apply = (cats: Record<string, CatalogFile>) => {
        if (seq !== latest.current.seq) return; // a later pick won
        try {
          latest.current.storage?.setItem(LANG_KEY, code);
        } catch {
          // storage full or blocked: the choice lasts for this tab only
        }
        switchTo(code, cats);
      };
      if (!info.userProvided || !fetchFn) {
        apply(latest.current.catalogs);
        return;
      }
      // Fetched on every pick, so an edited file shows without a reload.
      void loadLanguage(info, fetchFn).then((entry) => {
        if (entry) apply({ ...latest.current.catalogs, [code]: entry });
        else if (info.builtin) apply(latest.current.catalogs);
        // A user-provided language that can't be loaded isn't switched to.
      });
    },
    [fetchFn, switchTo],
  );
  useEffect(() => {
    setCurrent(lang);
    if (typeof document !== 'undefined') document.documentElement.lang = lang;
  }, [lang]);
  const value = useMemo(() => make(lang, setLang, languages, catalogs), [lang, setLang, languages, catalogs]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

/** The active language and its t(); English outside a provider. */
export function useT(): I18n {
  return useContext(Ctx) ?? english;
}
