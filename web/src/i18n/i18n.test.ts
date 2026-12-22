import { createElement } from 'react';
import { renderToString } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import en from '../../../internal/i18n/locales/en.json';
import {
  BUILTIN,
  CATALOGS,
  I18nProvider,
  intlLocale,
  pickLanguage,
  t,
  translate,
  translateIn,
  useT,
  type CatalogFile,
  type CatalogValue,
} from './index';
import { rich } from './rich';

const fake: Record<string, CatalogFile> = {
  en: {
    meta: { code: 'en', name: 'English', english_name: 'English', translator: '' },
    gui: {
      count: { one: '{n} exchange', other: '{n} exchanges' },
      hello: 'Hello {name}',
      only: 'Only in English',
    },
  },
  ja: {
    meta: { code: 'ja', name: '日本語', english_name: 'Japanese', translator: 'claude' },
    gui: { count: { other: '{n} 件' }, hello: 'こんにちは {name}' },
  },
  es: {
    meta: { code: 'es', name: 'Español', english_name: 'Spanish', translator: 'claude' },
    gui: { count: { one: '{n} intercambio', other: '{n} intercambios' } },
  },
};

describe('translate', () => {
  it('types keys from en.json', () => {
    // @ts-expect-error not a key of en.json's gui section
    t('no.such.key');
    expect(t('toolbar.clear')).toBe('Clear');
  });

  it('interpolates and keeps unknown placeholders', () => {
    expect(translateIn(fake, 'ja', 'hello', { name: 'Ana' })).toBe('こんにちは Ana');
    expect(translateIn(fake, 'ja', 'hello')).toBe('こんにちは {name}');
    expect(translateIn(fake, 'ja', 'hello', { other: 1 })).toBe('こんにちは {name}');
  });

  it('falls back to English, then the key', () => {
    expect(translateIn(fake, 'ja', 'only')).toBe('Only in English');
    expect(translateIn(fake, 'vi', 'hello', { name: 'x' })).toBe('Hello x');
    expect(translateIn(fake, 'ja', 'missing')).toBe('missing');
  });

  it('picks plural forms per language', () => {
    expect(translateIn(fake, 'en', 'count', { n: 1 })).toBe('1 exchange');
    expect(translateIn(fake, 'en', 'count', { n: 2 })).toBe('2 exchanges');
    expect(translateIn(fake, 'en', 'count', { n: 0 })).toBe('0 exchanges');
    expect(translateIn(fake, 'ja', 'count', { n: 1 })).toBe('1 件');
    expect(translateIn(fake, 'es', 'count', { n: 1 })).toBe('1 intercambio');
    expect(translateIn(fake, 'es', 'count', { n: 5 })).toBe('5 intercambios');
    // A missing form, or no n, is "other"; English's plural rules apply
    // to an English fallback.
    expect(translateIn(fake, 'ko', 'count', { n: 1 })).toBe('1 exchange');
    expect(translateIn(fake, 'en', 'count')).toBe('{n} exchanges');
    expect(translate('en', 'toolbar.held-count', { n: 1 })).toBe('1 request held');
  });

  it('formats Spanish as Latin American', () => {
    expect(intlLocale('es')).toBe('es-419');
    expect(intlLocale('ja')).toBe('ja');
  });
});

describe('pickLanguage', () => {
  const all = ['en', 'zh-CN', 'ja', 'ko', 'es'];
  it('prefers a stored language that still exists', () => {
    expect(pickLanguage('ja', ['ko'], all)).toBe('ja');
    expect(pickLanguage('zh-cn', [], all)).toBe('zh-CN');
  });
  it('falls back to the browser when the stored one is gone (Review Focus 2)', () => {
    expect(pickLanguage('vi', ['es-MX', 'en'], all)).toBe('es');
  });
  it('matches browser languages', () => {
    expect(pickLanguage(null, ['ko-KR', 'en'], all)).toBe('ko');
    expect(pickLanguage(null, ['fr', 'ja-JP'], all)).toBe('ja');
    expect(pickLanguage(null, ['fr'], all)).toBe('en');
    expect(pickLanguage(null, [], all)).toBe('en');
    expect(pickLanguage(null, ['en-GB', 'ja'], all)).toBe('en');
  });
  it('sends Traditional Chinese to Simplified while there is no Traditional catalog', () => {
    expect(pickLanguage(null, ['zh-TW'], all)).toBe('zh-CN');
    expect(pickLanguage(null, ['zh-Hant-HK', 'en'], all)).toBe('zh-CN');
    expect(pickLanguage(null, ['zh'], all)).toBe('zh-CN');
    expect(pickLanguage(null, ['zh-TW'], [...all, 'zh-TW'])).toBe('zh-TW');
    expect(pickLanguage(null, ['zh-HK'], [...all, 'zh-TW'])).toBe('zh-TW');
  });
});

describe('I18nProvider', () => {
  function Probe() {
    const { lang } = useT();
    return createElement('span', null, lang);
  }
  it('never stores a language it fell back to (Review Focus 2)', () => {
    const writes: string[] = [];
    const storage = {
      getItem: (k: string) => (k === 'pm.lang' ? 'vi' : null),
      setItem: (k: string, v: string) => void writes.push(`${k}=${v}`),
    };
    const codes = BUILTIN.map((l) => l.code);
    const want = codes.includes('es') ? 'es' : 'en';
    const html = renderToString(createElement(I18nProvider, { storage, browserLanguages: ['es-MX', 'en'], children: createElement(Probe) }));
    expect(html).toContain(`>${want}<`);
    expect(writes).toEqual([]);
  });
  it('gives English outside a provider', () => {
    expect(renderToString(createElement(Probe))).toContain('>en<');
  });
});

function placeholders(v: CatalogValue): string[] {
  const forms = typeof v === 'string' ? [v] : Object.values(v);
  const set = new Set<string>();
  for (const f of forms) for (const m of f.matchAll(/\{([A-Za-z0-9_]+)\}/g)) set.add(m[1]);
  return [...set].sort();
}

describe('built-in catalogs', () => {
  it('have English placeholders for every key', () => {
    const english = en.gui as Record<string, CatalogValue>;
    for (const [code, cat] of Object.entries(CATALOGS)) {
      expect(cat.meta.code).toBe(code);
      for (const [key, v] of Object.entries(cat.gui)) {
        expect(english[key], `${code}: ${key} is not an English key`).toBeDefined();
        expect(placeholders(v), `${code}: ${key}`).toEqual(placeholders(english[key]));
      }
    }
  });
  it('list the five built-in languages, English first', () => {
    expect(BUILTIN.map((l) => l.code)).toEqual(['en', 'zh-CN', 'ja', 'ko', 'es']);
    for (const l of BUILTIN.slice(1)) expect(CATALOGS[l.code].meta.translator).toBe('claude');
  });
  it('cover every English key', () => {
    for (const [code, cat] of Object.entries(CATALOGS)) {
      for (const key of Object.keys(en.gui)) expect(cat.gui[key], `${code}: ${key}`).toBeDefined();
    }
  });
  it('pick plural forms by each language rules', () => {
    expect(translate('en', 'toolbar.held-count', { n: 1 })).toBe('1 request held');
    const es1 = translate('es', 'toolbar.held-count', { n: 1 });
    const es2 = translate('es', 'toolbar.held-count', { n: 2 });
    expect(es1).toContain('1');
    expect(es2).toContain('2');
    expect(es1.replace('1', '')).not.toBe(es2.replace('2', ''));
    for (const code of ['zh-CN', 'ja', 'ko']) {
      const v = CATALOGS[code].gui['toolbar.held-count'];
      expect(typeof v === 'string' || Object.keys(v)).toEqual(typeof v === 'string' ? true : ['other']);
      expect(translate(code, 'toolbar.held-count', { n: 1 })).toContain('1');
    }
  });
});

describe('rich', () => {
  it('puts nodes in place of placeholders and keeps text as text', () => {
    const html = renderToString(
      createElement('p', null, rich('Run {cmd} or <b>{other}</b>, then {missing}', { cmd: createElement('code', null, 'pm api url'), other: 'x' })),
    );
    expect(html.replaceAll('<!-- -->', '')).toBe('<p>Run <code>pm api url</code> or &lt;b&gt;x&lt;/b&gt;, then {missing}</p>');
  });
});
