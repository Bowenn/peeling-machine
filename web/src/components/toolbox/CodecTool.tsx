// Codec tool (B4): base64 / base64url / URL / hex, decode or encode.
import { useMemo, useRef } from 'react';
import type { Exchange } from '../../types';
import { Icon } from '../../views/icons';
import { JsonViewer } from '../viewers/JsonViewer';
import { CopyButton, FoundIn, Msg, Section, SmallSeg, SourceChip } from './Toolbox';
import { bytesToHex, decode, detect, encode, parseQueryString, type Codec, type DecodeResult } from './codec';
import type { FoundValue } from './found';
import type { Toolbox } from './toolboxState';

type Pick = 'base64' | 'base64url' | 'url' | 'hex';

const PICKS: { value: Pick; label: string }[] = [
  { value: 'base64', label: 'base64' },
  { value: 'base64url', label: 'base64url' },
  { value: 'url', label: 'URL' },
  { value: 'hex', label: 'hex' },
];

const CODEC_NAME: Record<Codec, string> = {
  base64: 'base64',
  base64url: 'base64url',
  url: 'URL',
  'url-form': 'URL (form)',
  hex: 'hex',
};

const asPick = (c: Codec): Pick => (c === 'url-form' ? 'url' : c);

export function CodecTool({ api, found, selected }: { api: Toolbox; found: FoundValue[]; selected?: Exchange }) {
  const st = api.state.codec;
  const set = api.setCodec;
  const guesses = useMemo(() => (st.dir === 'decode' ? detect(st.input) : []), [st.input, st.dir]);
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
  }, [st.input, st.dir, codec]);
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
        label="Input"
        note={
          st.dir === 'encode' ? 'encode' : manual && auto && asPick(auto) !== pick ? <span className="tb-o">manual · auto suggests {CODEC_NAME[auto]}</span> : 'auto-detect'
        }
      >
        <div className="tb-row">
          <SmallSeg label="Codec" options={PICKS} value={pick} auto={st.dir === 'decode' && !manual && auto ? asPick(auto) : null} onChange={choose} />
          <span className="tb-sp" />
          <SmallSeg
            label="Direction"
            options={[
              { value: 'decode', label: 'Decode' },
              { value: 'encode', label: 'Encode' },
            ]}
            value={st.dir}
            onChange={(dir) => set({ dir, codec: dir === 'encode' ? codec : st.codec })}
          />
        </div>
        {pick === 'url' && (
          <div className="tb-row tb-mt8">
            <span className="tb-k">Mode</span>
            <SmallSeg
              label="URL mode"
              options={[
                { value: 'url', label: 'component' },
                { value: 'url-form', label: 'form (+ → space)' },
              ]}
              value={codec as 'url' | 'url-form'}
              onChange={(c) => set({ codec: c })}
            />
          </div>
        )}
        <textarea
          className={result && !result.ok ? 'tb-ta tb-mt8 bad' : 'tb-ta tb-mt8'}
          spellCheck={false}
          placeholder={st.dir === 'decode' ? 'Paste a value, or select text in a body and choose Decode…' : 'Text to encode'}
          value={st.input}
          onChange={(e) => set({ input: e.target.value, source: undefined })}
          aria-label="Codec input"
        />
        <div className="tb-meta">
          {st.input ? <SourceChip source={st.source} /> : <span>Decoding picks the likeliest codec as you paste. You can override it.</span>}
          <span className="tb-sp" />
          <span>
            {st.input.length} chars{shown ? ` → ${shown.bytes.length} B` : inBytes ? '' : ' · 0 B'}
          </span>
        </div>
        {result && !result.ok && (
          <>
            <Msg kind="err">
              Invalid {CODEC_NAME[codec]} {result.pos != null ? (
                <>
                  character <code>{st.input[result.pos]}</code> at offset {result.pos}.
                </>
              ) : (
                <>input: {result.error}.</>
              )}
            </Msg>
            {urlSuggest && (
              <div className="tb-hint">
                It looks URL-encoded.{' '}
                <button type="button" className="tb-ibtn" onClick={() => set({ codec: urlSuggest.codec })}>
                  URL-decode first
                </button>
              </div>
            )}
          </>
        )}
        {result?.ok && result.warnings.map((w) => <Msg key={w} kind="warn">{w}</Msg>)}
        {result?.ok && st.dir === 'decode' && !manual && guesses[0] && <Msg kind="hint">Looks like {CODEC_NAME[guesses[0].codec]}: {describeGuess(guesses[0].reason, st.input)}.</Msg>}
      </Section>

      <Section label="" className="tb-sec-out">
        <div className={stale ? 'tb-out stale' : 'tb-out'}>
          <div className="tb-ohd">
            <span className="tb-ohl">Output</span>
            {shown && (
              <>
                {shown.text !== null ? <span className="tb-ty">UTF-8</span> : <span className="tb-ty">binary</span>}
                {json && <span className="tb-ty">JSON</span>}
                {query && <span className="tb-ty">query</span>}
                <span>{shown.bytes.length} B</span>
                {shown.text === null && shown.bytes.length >= 2 && <span>· starts {bytesToHex(shown.bytes.subarray(0, 2)).replace(/(..)/, '$1 ')}{shown.bytes[0] === 0x1f && shown.bytes[1] === 0x8b ? ' (gzip)' : ''}</span>}
                {stale && <span>· last good result</span>}
              </>
            )}
            <span className="tb-sp" />
            {json && (
              <SmallSeg
                label="Output view"
                options={[
                  { value: 'tree', label: 'Tree' },
                  { value: 'text', label: 'Text' },
                ]}
                value={st.view}
                onChange={(view) => set({ view })}
              />
            )}
            {shown && <CopyButton text={outText} label="Copy output" />}
            <button
              type="button"
              className="tb-ibtn"
              disabled={!shown || shown.text === null || stale}
              title={
                shown && shown.text === null
                  ? 'Binary output cannot go back into the text input'
                  : st.dir === 'decode'
                    ? 'Decode the output again (chain URL → base64)'
                    : 'Decode the output with the same codec (check the round trip)'
              }
              onClick={() =>
                shown?.text != null && set({ input: shown.text, dir: 'decode', source: undefined, codec: st.dir === 'decode' ? null : codec })
              }
            >
              <Icon name="swapv" size={12} /> Swap
            </button>
          </div>
          {!shown ? (
            <div className="tb-obody dim">
              Text, JSON or a hex dump appears here.
              <br />
              Swap feeds the output back in, so you can chain URL → base64.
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
        {query && <Msg kind="hint">A query string is decoded per parameter, so %26 stays inside its value.</Msg>}
        {shown && shown.text === null && <Msg kind="hint">Not valid UTF-8, so it is shown as a hex dump.</Msg>}
      </Section>

      {selected && (
        <FoundIn
          exchangeId={selected.id}
          items={codecItems}
          current={st.input}
          onLoad={(f) => api.load(f.tool, f.value, { exchangeId: selected.id, where: f.where, path: f.path }, f.codec)}
          hint={(f) =>
            f.tool === 'jwt' ? (
              <span className="tb-a">JWT → JWT tool</span>
            ) : (
              CODEC_NAME[f.codec ?? 'base64']
            )
          }
        />
      )}
    </>
  );
}

function describeGuess(reason: string, input: string): string {
  if (reason.startsWith('base64url')) return /=\s*$/.test(input) ? 'URL-safe alphabet' : 'URL-safe alphabet, no padding';
  return reason;
}

// 8 bytes a row: the drawer is 420 px.
export function HexDump({ bytes, perRow = 8, max = 4096 }: { bytes: Uint8Array; perRow?: number; max?: number }) {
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
      {bytes.length > n && <div className="tb-ho">… {bytes.length - n} more bytes</div>}
    </div>
  );
}
