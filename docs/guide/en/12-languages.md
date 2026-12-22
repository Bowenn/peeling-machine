# Languages

The GUI, the phone pairing pages and the VS Code extension speak five languages: English, Simplified Chinese (`zh-CN`), Japanese (`ja`), Korean (`ko`) and Spanish (`es`, neutral Latin American). This chapter shows how a language is picked, what stays in English on purpose, and how to add a language of your own, or correct a built-in one, by dropping a file into a folder.

## Who translates

Claude translates from English, and **English is authoritative**: when a translation and the English text disagree, the English one is right. The language menu says so ("Translations by Claude; English is authoritative"), and every translated page of the documentation starts with a note naming the English page and the version it was translated from. Corrections are welcome as pull requests.

## Picking a language

### In the GUI

The GUI uses, in this order:

1. the language you picked in the toolbar's language menu (kept in this browser's `localStorage` as `pm.lang`);
2. the first of your browser's preferred languages that is available (`zh-TW`, `zh-HK` and other Chinese variants get Simplified Chinese, unless a file for that variant, such as `zh-TW.json`, is [installed](#adding-or-correcting-a-language));
3. English.

The menu lists the built-in languages and any [added by you](#adding-or-correcting-a-language), the latter marked "user-provided" with how much of each is translated; a built-in language you corrected is marked "with local changes". Dates and numbers follow the chosen language. A language you picked that is no longer available (its file was removed) falls back to the browser's choice.

### On the pairing pages

`/pair` and `/setup` ([Phones and other devices](02-capturing.md#phones-and-other-devices)) follow the phone's or browser's language (`Accept-Language`), and switch links at the bottom of each page set `?lang=<code>`, e.g. `http://192.168.1.5:9090/setup?lang=ja`. **Pair phone** in the GUI's toolbar opens `/pair` in the GUI's language.

### VS Code

The extension follows VS Code's display language (Command Palette → *Configure Display Language*); there is nothing to set. It speaks the five built-in languages only: language files added to a Peeling Machine instance don't reach it, because VS Code loads an extension's command and setting names only from files inside the extension.

## What stays in English

So that scripts, CI and agents can rely on it, and so error messages can be searched for:

- the command-line output, the logs, the API's error messages and the MCP server's output;
- the filter query syntax and its keywords (`host:`, `status:`, …), and keyboard keys;
- HTTP methods, status texts and technical terms such as header, proxy, TLS, CA, JWT, HAR, WebSocket;
- what the GUI writes into shared settings, such as the throttle rule name `Throttle: Slow 3G` in the rewrites file;
- your traffic: headers, bodies, hosts are shown as they are;
- the developer documentation (`docs/api.md`, `docs/ci.md`, …).

## Adding or correcting a language

A Peeling Machine instance reads extra language files from a folder, `--locales <dir>`, by default `locales` in the CA folder (`~/.peeling-machine/locales/`). A missing default folder is fine.

```bash
peeling-machine --locales ~/.peeling-machine/locales
```

- Each `<code>.json` in the folder is a language: `vi.json` adds Vietnamese, `zh-TW.json` Traditional Chinese, `es-ES.json` Spanish from Spain.
- A file for a built-in language (`ja.json`) corrects it key by key: what the file has wins, the rest stays built in.
- A key the file doesn't have, or one that was dropped as invalid, falls back to the built-in translation of that language, if there is one, then to English. A half-finished file works.
- `en.json` is ignored with a warning: English is the source.
- The folder is watched: a changed file is picked up without a restart (an open GUI tab sees it on its next reload, or when you pick the language again). A broken edit keeps the previous version and warns once; a removed file drops the language.
- One folder serves every device that opens this instance, phones included.

### Start from a template

```bash
peeling-machine locales template vi > ~/.peeling-machine/locales/vi.json
```

`template <code>` prints a file to fill in: every key with the English text as its value. `--from <builtin>` starts from a built-in translation instead (`peeling-machine locales template es-ES --from es`).

The file has four parts: `meta` (the language's `code`, its `name` in itself, its `english_name`, and `translator`: your name or `community`), `gui` (the GUI's texts), `pages` (the pairing pages' texts) and `source` (which English text each translation was made from, filled in by `template`). Keep `{name}` placeholders exactly as the English text has them; a value can be plural forms (`one`, `few`, `many`, `other`, …; `other` is required).

### Check it

```bash
peeling-machine locales check ~/.peeling-machine/locales/vi.json
peeling-machine locales list
```

`check <file>` reports keys that are missing, keys whose English text changed since they were translated (stale), and keys that will be dropped, with the reason, and how much of the language is translated; it exits with `1` when the file has an error or a key would be dropped (missing and stale keys are not errors). `list` shows what an instance would load from the folder (`--locales <dir>` for another one), with how complete each language is. Completeness counts translated keys: a value still identical to the English text counts as untranslated, so a fresh template is at 0%, and words that legitimately stay the same in your language (such as "JSON") count as untranslated too.

The rules a file must follow:

- the file name (without `.json`) is the language code in `meta.code`, a valid language tag (`vi`, `pt-BR`, `zh-TW`);
- at most 1 MiB, valid JSON, no fields other than the four above;
- values are plain text, at most 2 KiB each, no control characters except a line break. HTML or markdown is shown as typed, never interpreted;
- the `{placeholders}` of a value are the same as in English.

Problems are reported on the instance's stderr, never in the GUI.

### Send it upstream

A language that works for you can become a built-in one: send the file as a pull request to the project. The file format and the steps are described in [`docs/i18n.md`](../../i18n.md).
