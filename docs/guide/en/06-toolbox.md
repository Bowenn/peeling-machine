# Toolbox, diff and shortcut buttons

Three helpers in the GUI: a toolbox that decodes what you find in traffic (base64, URL encoding, hex, JWTs, timestamps), a diff of two exchanges, and shortcut buttons that run your frequent actions in one click or one key. The chapter ends with the GUI's keyboard keys.

## Toolbox

Everything in the toolbox runs in the page. Decoded values and tokens are never sent anywhere and never written to storage: each tool keeps its input in memory for the session.

**Tools** in the toolbar (or `t`) opens the Tools tab of the right-hand drawer, next to Breakpoints:

- **Codec**: base64, base64url, URL (component or form) and hex, decode or encode. Decoding guesses the codec as you paste (marked **AUTO**; click another to override) and accepts what people paste: whitespace, missing padding, either base64 alphabet, `0x` / `\x` / colon-separated hex. Output is text, a JSON tree, a parameter table for a query string, or a hex dump for binary. A bad character is reported with its offset. **Swap** feeds the output back in, so URL → base64 chains.
- **JWT**: a token, a `Bearer …` header or a cookie value. Header, payload and signature keep one colour each; registered claims are listed with local dates, and a pill says active / expired / not yet valid / no expiry from your clock. Encrypted tokens (JWE) and `alg: none` are called out. The signature is shown, never checked.
- **Time**: Unix seconds, milliseconds, microseconds or nanoseconds (picked by length, overridable), ISO 8601 and HTTP dates, shown as local time, UTC, relative time and Unix values.
- **Found in #N** lists the selected exchange's decodable values (JWTs in `Authorization` / cookies, base64 and URL-encoded strings, timestamps in headers and JSON bodies); a click loads one into its tool.

In the detail pane itself:

- an `Authorization` or cookie header holding a JWT gets a **Decode JWT** chip with the token's status;
- timestamps in the JSON viewer get a hover card with the date;
- selected text in headers or bodies gets a **Decode… · Copy** pill.

## Diff

**Diff** compares two exchanges in the detail pane.

1. Start it with **Diff…** in the detail header (or `d`). The selection becomes A.
2. Pick B: the menu suggests one (a replay's original, the previous or next call to the same endpoint), or **Pick in the list…** (`d` again) lets you click any row in any view. A replay has a one-click **Diff with #n**, and ⌘/Ctrl-click on a row diffs it with the selection. **Reopen last diff** brings the previous pair back.

The diff shows:

- the request line and the query parameters;
- the header tables; volatile headers such as `Date` and `X-Request-Id` are ignored by default, but listed;
- the bodies as a line diff with word highlights (JSON pretty-printed first, keys optionally sorted), side by side or unified, with unchanged lines folded. Bodies over 256 KiB per side, and binary bodies, get a size and same / different check instead.

A and B are tagged in every view. Esc or × goes back to the exchange. TCP and UDP exchanges can't be diffed.

## Shortcut buttons

Shortcut buttons sit in the filter bar, right of **★ Saved**. Each one runs an action:

- replay the selected exchange;
- apply a saved filter;
- turn a throttle profile on or off;
- turn a breakpoint rule on or off;
- clear the captures.

Add one with **+**, or with the pin on a saved filter, on a throttle profile in Rules, or on a breakpoint rule. Pick the action, its target and a label, and optionally press a key.

- Keys need a modifier (⌥ key, ⇧⌥ key, Ctrl ⇧ key) or are F2 / F4 / F8 / F9. The editor refuses the GUI's own keys and the browser's, and offers to move a key that another button has.
- Toggle buttons light up while their filter, profile or breakpoint is on.
- Right-click a button to edit, move or remove it; **Manage shortcuts…** reorders them all.
- A keyboard Clear asks for a second press within 3 s.
- Buttons that don't fit fold into **⋯ +N**.

Buttons are kept in this browser's `localStorage` (`pm.shortcuts`).

## Keyboard keys

`?` lists every key, your shortcut buttons' included. The built-in ones:

| Key | Does |
| --- | --- |
| `1`, `2`, `3` | List, Timeline, Domains |
| `/` | jump to the filter query |
| `Esc` | clear the query (in the query field); cancel picking a diff or close the diff; close a dialog |
| `t` | open the Tools tab |
| `d` | Diff…, then pick in the list |
| `?` | the list of keys |
| `↑` / `↓` | move the selection (List) |

The Timeline and Domains views have their own keys ([Views](03-reading.md#views)). Keys don't fire while you type in a field or while a dialog is open.
