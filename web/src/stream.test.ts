import { describe, expect, it } from 'vitest';
import {
  formatOffset,
  messagePreview,
  methodClass,
  methodLabel,
  streamSummary,
  visibleMessages,
  windowRange,
} from './stream';
import type { StreamMessage } from './types';

const b64 = (s: string | number[]) =>
  btoa(typeof s === 'string' ? s : String.fromCharCode(...s));

describe('labels', () => {
  it('shows the kind for streams and the method for http', () => {
    expect(methodLabel({ method: 'POST' })).toBe('POST');
    expect(methodLabel({ kind: 'http', method: 'GET' })).toBe('GET');
    expect(methodLabel({ kind: 'ws', method: 'GET' })).toBe('WS');
    expect(methodLabel({ kind: 'udp', method: '' })).toBe('UDP');
    expect(methodClass({ kind: 'tcp', method: '' })).toBe('kind-tcp');
    expect(methodClass({ method: 'GET' })).toBe('method-GET');
  });
  it('summarizes a stream', () => {
    const stream = { client_bytes: 1000, server_bytes: 2048, client_messages: 2, server_messages: 1 };
    expect(streamSummary({ kind: 'tcp', stream })).toBe('3 chunks · 3.0 KiB');
    expect(streamSummary({ kind: 'udp', stream: { ...stream, client_messages: 1, server_messages: 0 } })).toMatch(/^1 datagram ·/);
    expect(streamSummary({ kind: 'tcp', stream: { ...stream, passthrough: true, sni: 'bank.test' } })).toBe(
      'TLS passthrough · bank.test · 3.0 KiB',
    );
    expect(streamSummary({ kind: 'tcp' })).toBe('');
  });
  it('formats offsets', () => {
    expect(formatOffset(1500)).toBe('+1.500 ms');
    expect(formatOffset(2_345_000)).toBe('+2.345 s');
    expect(formatOffset(123_500_000)).toBe('+2:03.5');
  });
});

describe('messages', () => {
  const msgs: StreamMessage[] = [
    { from: 'client', t_us: 1, type: 'text', size: 5, data: b64('hello') },
    { from: 'server', t_us: 2, type: 'ping', size: 0 },
    { from: 'server', t_us: 3, type: 'binary', size: 3, data: b64([0, 1, 255]) },
    { from: 'client', t_us: 4, size: 9, data: b64('a\u0000b\u0000c\u0000d\u0000e') },
    { from: 'server', t_us: 5, type: 'close', size: 6, data: b64([3, 232, 98, 121, 101, 33]) },
    { from: 'client', t_us: 6, type: 'text', size: 900 },
  ];
  it('filters by sender and pings', () => {
    expect(visibleMessages(msgs, 'all', false)).toEqual([0, 1, 2, 3, 4, 5]);
    expect(visibleMessages(msgs, 'server', true)).toEqual([2, 4]);
    expect(visibleMessages(msgs, 'client', false)).toEqual([0, 3, 5]);
  });
  it('previews text, binary, close and missing data', () => {
    expect(messagePreview(msgs[0])).toBe('hello');
    expect(messagePreview(msgs[2])).toBe('00 01 ff');
    expect(messagePreview(msgs[3])).toBe('61 00 62 00 63 00 64 00 65');
    expect(messagePreview(msgs[4])).toBe('close 1000 bye!');
    expect(messagePreview(msgs[5])).toBe('(not captured)');
    expect(messagePreview({ from: 'client', t_us: 0, size: 0 })).toBe('(empty)');
    expect(messagePreview({ from: 'client', t_us: 0, type: 'text', size: 20, data: b64('x'.repeat(20)) }, 8)).toBe('xxxxxxxx…');
    expect(messagePreview({ from: 'client', t_us: 0, size: 6, data: b64('a\nb\tc') })).toBe('a·b·c');
  });
  it('windows rows', () => {
    expect(windowRange(0, 100, 20, 1000, 2)).toEqual([0, 7]);
    expect(windowRange(400, 100, 20, 1000, 2)).toEqual([18, 27]);
    expect(windowRange(400, 100, 20, 10, 2)).toEqual([18, 18]);
  });
});

describe('views with streams', async () => {
  const { barKind, labelTone, statusText, treePathKey } = await import('./views/exchange');
  const base = {
    id: 1, started_at: '2026-12-18T12:00:00Z', duration_ms: 5, scheme: 'tcp' as const, method: '', host: 'db:5432',
    path: '', req_headers: [], status: 0,
  };
  it('labels, tones and colours streams by kind', () => {
    expect(labelTone({ kind: 'ws', method: 'GET' })).toBe('a');
    expect(labelTone({ kind: 'tcp', method: '' })).toBe('p');
    expect(labelTone({ method: 'POST' })).toBe('y');
    expect(statusText({ ...base, kind: 'tcp', state: 'done' })).toBe('—');
    expect(statusText({ ...base, kind: 'tcp', state: 'receiving' })).toBe('…');
    expect(statusText({ ...base, state: 'done' })).toBe('…'); // http without status: no response
    expect(barKind({ ...base, kind: 'udp', state: 'done' })).toBe('c2');
    expect(barKind({ ...base, kind: 'tcp', state: 'pending' })).toBe('pend');
    expect(barKind({ ...base, kind: 'tcp', state: 'done', error: 'refused' })).toBe('cx');
  });
  it('groups tcp / udp under a path of their own in the Domains tree', () => {
    expect(treePathKey({ kind: 'tcp', path: '' }, false)).toBe('(tcp)');
    expect(treePathKey({ kind: 'ws', path: '/chat?x=1' }, false)).toBe('/chat');
    expect(treePathKey({ path: '' }, false)).toBe('/');
  });
});
