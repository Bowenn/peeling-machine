// Codec tool (B4): base64 / base64url / URL / hex, decode or encode.
import { useMemo, useRef } from 'react';
import type { Exchange } from '../../types';
import { Icon } from '../../views/icons';
import { rich, useT, type Key } from '../../i18n';
import { JsonViewer } from '../viewers/JsonViewer';
import { CopyButton, FoundIn, Msg, Section, SmallSeg, SourceChip } from './Toolbox';
import { bytesToHex, decode, detect, encode, parseQueryString, type Codec, type DecodeResult, type Guess } from './codec';
import type { FoundValue } from './found';
import type { Toolbox } from './toolboxState';

type Pick = 'base64' | 'base64url' | 'url' | 'hex';

const PICKS: { value: Pick; label: string }[] = [
  { value: 'base64', label: 'base64' },
  { value: 'base64url', label: 'base64url' },
  { value: 'url', label: 'URL' },
  { value: 'hex', label: 'hex' },
];

// Codec names as shown in messages ("Invalid base64 …", "Looks like URL").
const CODEC_NAME: Record<Codec, Key> = {
  base64: 'toolbox.codec.name.base64',
  base64url: 'toolbox.codec.name.base64url',
  url: 'toolbox.codec.name.url',
  'url-form': 'toolbox.codec.name.url-form',
  hex: 'toolbox.codec.name.hex',
};

const asPick = (c: Codec): Pick => (c === 'url-form' ? 'url' : c);

export function CodecTool({ api, found, selected }: { api: Toolbox; found: FoundValue[]; selected?: Exchange }) {
  const { t, lang } = useT();
  const name = (c: Codec) => t(CODEC_NAME[c]);
  const st = api.state.codec;
  const set = api.setCodec;
  // lang: the guesses' reasons are display text.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const guesses = useMemo(() => (st.dir === 'decode' ? detect(st.input) : []), [st.input, st.dir, lang]);
  const auto = guesses[0]?.codec ?? null;
  const codec: Codec = st.codec ?? auto ?? 'base64';
  const pick = asPick(codec);
  const form = codec === 'url-form';
  const manual = st.codec != null;

  // Decoding keeps the last good result, shown greyed out while the input is wrong.
  const lastGood = useRef<{ result: DecodeResult & { ok: true }; codec: Codec } | null>(null);
  const result = useMemo((): DecodeResult | null => {
    if (!st.input) return null;
    if (st.dir === 'encode') return { ok: true, bytes: new TextEncoder().encode(encode(codec, st.input)), text: encode(codec, st.input), warnings: [] };
    return decode(codec, st.input);
    // lang: errors and warnings are display text.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [st.input, st.dir, codec, lang]);
  if (result?.ok) lastGood.current = { result, codec };
  if (!st.input) lastGood.current = null;
  const shown = result?.ok ? result : lastGood.current?.result;
  const stale = !!result && !result.ok && !!shown;

  const urlSuggest = result && !result.ok && guesses.find((g) => g.codec === 'url' || g.codec === 'url-form');
  const json = useMemo(() => {
    if (!shown?.text || st.dir === 'encode') return null;
    const t = shown.text.trim();
    if (!(t.startsWith('{') || t.startsWith('['))) return null;
    try {
      JSON.parse(t);
      return t;
    } catch {
      return null;
    }
  }, [shown, st.dir]);
  // A query string is decoded per parameter (from the input), so an encoded
  // "&" stays inside its value.
  const query = useMemo(
    () => (shown?.text && st.dir === 'decode' && !json && codec.startsWith('url') ? parseQueryString(st.input) : null),
    [shown, st.dir, st.input, json, codec],
  );
  const outText = shown ? (shown.text ?? bytesToHex(shown.bytes)) : '';
  const inBytes = new TextEncoder().encode(st.input).length;

  const choose = (p: Pick) => {
    if (st.dir === 'decode' && auto && asPick(auto) === p) set({ codec: null });
    else set({ codec: p === 'url' && form ? 'url-form' : p });
  };

  const codecItems = found.filter((f) => f.tool === 'codec' || f.tool === 'jwt');

  return (
    <>
      <Section
        label={t('toolbox.codec.input')}
        note={
          st.dir === 'encode' ? (
            t('toolbox.codec.note-encode')
          ) : manual && auto && asPick(auto) !== pick ? (
            <span className="tb-o">{t('toolbox.codec.note-manual', { codec: name(auto) })}</span>
          ) : (
            t('toolbox.codec.note-auto')
          )
        }
      >
        <div className="tb-row">
          <SmallSeg label={t('toolbox.codec.codec')} options={PICKS} value={pick} auto={st.dir === 'decode' && !manual && auto ? asPick(auto) : null} onChange={choose} />
          <span className="tb-sp" />
          <SmallSeg
            label={t('toolbox.codec.direction')}
            options={[
              { value: 'decode', label: t('toolbox.codec.decode') },
              { value: 'encode', label: t('toolbox.codec.encode') },
            ]}
            value={st.dir}
            onChange={(dir) => set({ dir, codec: dir === 'encode' ? codec : st.codec })}
          />
        </div>
        {pick === 'url' && (
          <div className="tb-row tb-mt8">
            <span className="tb-k">{t('toolbox.codec.mode')}</span>
            <SmallSeg
              label={t('toolbox.codec.url-mode')}
              options={[
                { value: 'url', label: t('toolbox.codec.mode-component') },
                { value: 'url-form', label: t('toolbox.codec.mode-form') },
              ]}
              value={codec as 'url' | 'url-form'}
              onChange={(c) => set({ codec: c })}
            />
          </div>
        )}
        <textarea
          className={result && !result.ok ? 'tb-ta tb-mt8 bad' : 'tb-ta tb-mt8'}
          spellCheck={false}
          placeholder={st.dir === 'decode' ? t('toolbox.codec.placeholder-decode') : t('toolbox.codec.placeholder-encode')}
          value={st.input}
          onChange={(e) => set({ input: e.target.value, source: undefined })}
          aria-label={t('toolbox.codec.input-label')}
        />
        <div className="tb-meta">
          {st.input ? <SourceChip source={st.source} /> : <span>{t('toolbox.codec.hint')}</span>}
          <span className="tb-sp" />
          <span>
            {t('toolbox.chars', { n: st.input.length })}
            {shown ? ` → ${shown.bytes.length} B` : inBytes ? '' : ' · 0 B'}
          </span>
        </div>
        {result && !result.ok && (
          <>
            <Msg kind="err">
              {result.pos != null
                ? rich(t('toolbox.codec.err-char', { codec: name(codec), pos: result.pos }), { char: <code>{st.input[result.pos]}</code> })
                : t('toolbox.codec.err-input', { codec: name(codec), error: result.error })}
            </Msg>
            {urlSuggest && (
              <div className="tb-hint">
                {t('toolbox.codec.looks-url')}{' '}
                <button type="button" className="tb-ibtn" onClick={() => set({ codec: urlSuggest.codec })}>
                  {t('toolbox.codec.url-decode-first')}
                </button>
              </div>
            )}
          </>
        )}
        {result?.ok && result.warnings.map((w) => <Msg key={w} kind="warn">{w}</Msg>)}
        {result?.ok && st.dir === 'decode' && !manual && guesses[0] && <Msg kind="hint">{t('toolbox.codec.looks-like', { codec: name(guesses[0].codec), reason: describeGuess(guesses[0], st.input, t) })}</Msg>}
      </Section>

      <Section label="" className="tb-sec-out">
        <div className={stale ? 'tb-out stale' : 'tb-out'}>
          <div className="tb-ohd">
            <span className="tb-ohl">{t('toolbox.codec.output')}</span>
            {shown && (
              <>
                {shown.text !== null ? <span className="tb-ty">UTF-8</span> : <span className="tb-ty">{t('toolbox.codec.binary')}</span>}
                {json && <span className="tb-ty">JSON</span>}
                {query && <span className="tb-ty">{t('toolbox.codec.query')}</span>}
                <span>{shown.bytes.length} B</span>
                {shown.text === null && shown.bytes.length >= 2 && (
                  <span>
                    {t('toolbox.codec.starts', { hex: bytesToHex(shown.bytes.subarray(0, 2)).replace(/(..)/, '$1 ') })}
                    {shown.bytes[0] === 0x1f && shown.bytes[1] === 0x8b ? ' (gzip)' : ''}
                  </span>
                )}
                {stale && <span>{t('toolbox.codec.last-good')}</span>}
              </>
            )}
            <span className="tb-sp" />
            {json && (
              <SmallSeg
                label={t('toolbox.codec.output-view')}
                options={[
                  { value: 'tree', label: t('toolbox.codec.view-tree') },
                  { value: 'text', label: t('toolbox.codec.view-text') },
                ]}
                value={st.view}
                onChange={(view) => set({ view })}
              />
            )}
            {shown && <CopyButton text={outText} label={t('toolbox.codec.copy-output')} />}
            <button
              type="button"
              className="tb-ibtn"
              disabled={!shown || shown.text === null || stale}
              title={
                shown && shown.text === null
                  ? t('toolbox.codec.swap-binary')
                  : st.dir === 'decode'
                    ? t('toolbox.codec.swap-decode')
                    : t('toolbox.codec.swap-encode')
              }
              onClick={() =>
                shown?.text != null && set({ input: shown.text, dir: 'decode', source: undefined, codec: st.dir === 'decode' ? null : codec })
              }
            >
              <Icon name="swapv" size={12} /> {t('toolbox.codec.swap')}
            </button>
          </div>
          {!shown ? (
            <div className="tb-obody dim">
              {t('toolbox.codec.empty-1')}
              <br />
              {t('toolbox.codec.empty-2')}
            </div>
          ) : json && st.view === 'tree' ? (
            <div className="tb-obody tb-json">
              <JsonViewer text={json} bare />
            </div>
          ) : query ? (
            <div className="tb-obody tb-qt">
              {query.map(([k, v], i) => (
                <div key={i} className="tb-qr">
                  <span className="tb-qk">{k}</span>
                  <span className="tb-qv">{v}</span>
                </div>
              ))}
            </div>
          ) : shown.text !== null ? (
            <div className="tb-obody">{json ? JSON.stringify(JSON.parse(json), null, 2) : shown.text}</div>
          ) : (
            <HexDump bytes={shown.bytes} />
          )}
        </div>
        {query && <Msg kind="hint">{t('toolbox.codec.query-hint')}</Msg>}
        {shown && shown.text === null && <Msg kind="hint">{t('toolbox.codec.hex-hint')}</Msg>}
      </Section>

      {selected && (
        <FoundIn
          exchangeId={selected.id}
          items={codecItems}
          current={st.input}
          onLoad={(f) => api.load(f.tool, f.value, { exchangeId: selected.id, where: f.where, path: f.path }, f.codec)}
          hint={(f) =>
            f.tool === 'jwt' ? (
              <span className="tb-a">{t('toolbox.codec.found-jwt')}</span>
            ) : (
              name(f.codec ?? 'base64')
            )
          }
        />
      )}
    </>
  );
}

function describeGuess(g: Guess, input: string, t: (k: Key) => string): string {
  if (g.why === 'b64url-alphabet') return /=\s*$/.test(input) ? t('toolbox.codec.why.url-safe') : t('toolbox.codec.why.url-safe-no-padding');
  return g.reason;
}

// 8 bytes a row: the drawer is 420 px.
export function HexDump({ bytes, perRow = 8, max = 4096 }: { bytes: Uint8Array; perRow?: number; max?: number }) {
  const { t } = useT();
  const rows = [];
  const n = Math.min(bytes.length, max);
  for (let i = 0; i < n; i += perRow) {
    const chunk = [...bytes.subarray(i, Math.min(i + perRow, n))];
    rows.push(
      <div key={i}>
        <span className="tb-ho">{i.toString(16).padStart(4, '0')}</span>
        {'  '}
        {chunk.map((b) => b.toString(16).padStart(2, '0')).join(' ').padEnd(perRow * 3 - 1, ' ')}
        {'  '}
        {chunk.map((b, j) =>
          b >= 32 && b < 127 ? (
            <span key={j} className="tb-ha">
              {String.fromCharCode(b)}
            </span>
          ) : (
            <span key={j} className="tb-hn">
              .
            </span>
          ),
        )}
      </div>,
    );
  }
  return (
    <div className="tb-obody tb-hex">
      {rows}
      {bytes.length > n && <div className="tb-ho">{t('toolbox.codec.more-bytes', { n: bytes.length - n })}</div>}
    </div>
  );
}
