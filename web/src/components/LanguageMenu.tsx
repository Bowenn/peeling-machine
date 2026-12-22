import { useEffect, useRef, useState } from 'react';
import { useT, type LangInfo } from '../i18n';

/**
 * The toolbar's language picker: the languages by their own names (English
 * name beside), the current one checked, and the note that Claude
 * translated them from English, which stays authoritative. Languages from
 * the server's --locales folder follow the built-in ones, marked
 * user-provided with their completeness; a built-in language with
 * overrides there is marked "with local changes".
 */
export function LanguageMenu() {
  const { t, lang, setLang, languages } = useT();
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const close = (ev: Event) => {
      if (ev instanceof KeyboardEvent ? ev.key === 'Escape' : !ref.current?.contains(ev.target as Node)) setOpen(false);
    };
    document.addEventListener('pointerdown', close);
    document.addEventListener('keydown', close);
    return () => {
      document.removeEventListener('pointerdown', close);
      document.removeEventListener('keydown', close);
    };
  }, [open]);
  const current = languages.find((l) => l.code === lang);
  const builtin = languages.filter((l) => l.builtin);
  const outside = languages.filter((l) => !l.builtin);
  const item = (l: LangInfo) => {
    const tag = l.builtin
      ? l.userProvided
        ? t('lang.overridden')
        : ''
      : `${t('lang.user-provided')} · ${t('lang.completeness', { pct: Math.floor(l.completeness * 100 + 1e-9) })}`;
    return (
      <button
        key={l.code}
        type="button"
        role="menuitemradio"
        aria-checked={l.code === lang}
        lang={l.code}
        onClick={() => {
          setLang(l.code);
          setOpen(false);
        }}
      >
        <span className="mk">{l.code === lang ? '✓' : ''}</span>
        <span className="lang-label">
          <span className="lang-name">{l.name}</span>
          {tag && (
            <span className="lang-tag" lang={lang}>
              {tag}
            </span>
          )}
        </span>
        {l.englishName !== l.name && <span className="lang-en">{l.englishName}</span>}
      </button>
    );
  };
  return (
    <div className="lang-menu" ref={ref}>
      <button
        type="button"
        className="btn lang-btn"
        aria-haspopup="menu"
        aria-expanded={open}
        title={current ? `${t('lang.button-title')}: ${current.name}` : t('lang.button-title')}
        onClick={() => setOpen((o) => !o)}
      >
        <svg width={12} height={12} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth={1.4} aria-hidden="true">
          <circle cx="8" cy="8" r="6.2" />
          <path d="M1.8 8h12.4M8 1.8c1.8 1.7 2.7 3.8 2.7 6.2S9.8 12.5 8 14.2M8 1.8C6.2 3.5 5.3 5.6 5.3 8s.9 4.5 2.7 6.2" />
        </svg>
        <span className="tb-lbl">{current?.name ?? lang}</span>
        <span className="lang-code">{lang}</span>
      </button>
      {open && (
        <div className="lang-pop" role="menu" aria-label={t('lang.button-title')}>
          {builtin.map(item)}
          {outside.length > 0 && <div className="lang-sep" role="separator" />}
          {outside.map(item)}
          <div className="lang-note">{t('lang.note')}</div>
          {outside.length > 0 && <div className="lang-note lang-user-note">{t('lang.user-note')}</div>}
        </div>
      )}
    </div>
  );
}
