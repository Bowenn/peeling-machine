// Pure helpers for decoded frames of a tcp stream (protocol decoders, see
// docs/protocols.md): field values as text, one-line summaries, filtering.
import { base64ToBytes } from './body';
import { t } from './i18n';
import { messagePreview, type DirFilter } from './stream';
import type { DecodedField, DecodedFrame, DecodedStream } from './types';

const HEX_MAX = 64; // bytes shown as hex in a field value

/** A field's value as text: numbers as is, uint64 exact, bytes as hex, strings and JSON as JSON. */
export function fieldValueText(f: DecodedField, hexMax = HEX_MAX): string {
  switch (f.type) {
    case 'uint8':
    case 'uint16':
    case 'uint32':
    case 'uint64':
      return String(f.value);
    case 'bytes': {
      const b = base64ToBytes(typeof f.value === 'string' ? f.value : undefined);
      if (b.length === 0) return t('stream.field.empty');
      let hex = '';
      for (let i = 0; i < Math.min(b.length, hexMax); i++) hex += b[i].toString(16).padStart(2, '0');
      return b.length > hexMax ? t('stream.field.hex-cut', { hex, n: b.length }) : `0x${hex}`;
    }
    default:
      return JSON.stringify(f.value) ?? '';
  }
}

/** One line for the frame list: its fields as name=value, the error, or the raw preview. */
export function frameSummary(f: DecodedFrame, max = 160): string {
  let out: string;
  if (f.fields?.length) {
    out = f.fields.map((x) => `${x.name}=${fieldValueText(x, 16)}`).join(' ');
    if (f.error) out += ` · ${f.error}`;
  } else if (f.error) {
    out = f.error;
  } else {
    out = messagePreview({ from: f.from, t_us: f.t_us, size: f.size, data: f.data }, max);
  }
  return out.length > max ? out.slice(0, max) + '…' : out;
}

/** Indexes of the frames to list, by sender. */
export function visibleFrames(frames: readonly DecodedFrame[], dir: DirFilter): number[] {
  const out: number[] = [];
  frames.forEach((f, i) => {
    if (dir === 'all' || f.from === dir) out.push(i);
  });
  return out;
}

/** Which protocol decoded what: "kv", or "kv-req ↑ · kv-resp ↓" when the directions differ. */
export function decodedTitle(d: Pick<DecodedStream, 'client' | 'server'>): string {
  if (d.client && d.client === d.server) return d.client;
  return [d.client && `${d.client} ↑`, d.server && `${d.server} ↓`].filter(Boolean).join(' · ');
}
