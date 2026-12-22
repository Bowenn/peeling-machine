// The GUI's translations (B6): see core.ts (catalogs, t, matching) and
// provider.tsx (I18nProvider, useT).
export * from './core';
export { I18nProvider, useT, LANG_KEY } from './provider';
export type { I18n } from './provider';
export { rich } from './rich';
export { cleanGui, fetchCatalog, fetchLocales, loadLanguage, mergeLanguages, startRemote } from './remote';
export type { FetchFn, RemoteLanguage, RemoteStart } from './remote';
