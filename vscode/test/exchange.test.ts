import { describe, expect, it } from 'vitest';
import { bodyText, description, Exchange, label, render, renderCap, replayable, tone } from '../src/exchange';

const b64 = (s: string | Buffer) => Buffer.from(s).toString('base64');

const http: Exchange = {
  id: 42,
  kind: 'http',
  started_at: '2026-12-20T10:00:00Z',
  duration_ms: 184,
  scheme: 'https',
  method: 'POST',
  host: 'api.example.com:443',
  path: '/v1/users?page=2',
  req_headers: [['Content-Type', 'application/json']],
  req_body: b64('{"name":"a"}'),
  status: 201,
  resp_headers: [['Content-Encoding', 'gzip']],
  resp_body: b64('\x1f\x8b…'),
  resp_decoded: { encoding: 'gzip', body: b64('{"id":7}') },
  state: 'done',
};

describe('tree rows', () => {
  it('labels http, ws and raw streams', () => {
    expect(label(http)).toBe('POST api.example.com/v1/users?page=2');
    expect(label({ ...http, kind: 'ws', host: 'x:8443' })).toBe('WS x:8443/v1/users?page=2');
    expect(label({ id: 1, kind: 'tcp', host: 'db:5432', started_at: '' })).toBe('TCP db:5432');
    expect(label({ id: 1, kind: '', host: 'a', scheme: 'http', method: 'GET', path: '/', started_at: '' })).toBe('GET a/');
  });

  it('describes status, time, state, failures and replays', () => {
    expect(description(http)).toBe('201 · 184 ms');
    expect(description({ ...http, state: 'pending' })).toBe('pending');
    expect(description({ ...http, error: 'dial tcp: refused', status: 0 })).toBe('failed · 184 ms');
    expect(description({ ...http, replay_of: 7, duration_ms: 2500 })).toBe('201 · 2.50 s · replay of #7');
    expect(description({ id: 1, kind: 'udp', host: 'dns:53', started_at: '', state: 'done', stream: { client_bytes: 100, server_bytes: 2000 } })).toBe(
      '2.1 KiB',
    );
  });

  it('tones and replayability', () => {
    expect(tone(http)).toBe('ok');
    expect(tone({ ...http, status: 503 })).toBe('server');
    expect(tone({ ...http, status: 404 })).toBe('client');
    expect(tone({ ...http, state: 'held' })).toBe('live');
    expect(replayable(http)).toBe(true);
    expect(replayable({ ...http, kind: 'ws' })).toBe(true);
    expect(replayable({ ...http, kind: 'tcp' })).toBe(false);
  });
});

describe('bodyText', () => {
  it('pretty-prints JSON, keeps text, dumps binary as hex', () => {
    expect(bodyText(b64('{"a":[1,2]}'))).toBe('{\n  "a": [\n    1,\n    2\n  ]\n}');
    expect(bodyText(b64('hello\nworld'))).toBe('hello\nworld');
    expect(bodyText(b64(Buffer.from([0, 1, 2, 0x41])))).toBe('00000000  00 01 02 41' + ' '.repeat(36) + '  ...A');
    expect(bodyText(undefined)).toBe('');
  });

  it('cuts long bodies', () => {
    const t = bodyText(b64('x'.repeat(renderCap + 10)));
    expect(t.endsWith('… 10 B more not shown')).toBe(true);
  });
});

describe('render', () => {
  it('renders request, response and the decoded body', () => {
    const t = render(http);
    expect(t).toContain('# #42 · http · 2026-12-20T10:00:00Z · 184 ms');
    expect(t).toContain('POST https://api.example.com/v1/users?page=2\nContent-Type: application/json\n\n{\n  "name": "a"\n}');
    expect(t).toContain('HTTP 201\nContent-Encoding: gzip\n\n[gzip decoded]\n{\n  "id": 7\n}');
  });

  it('renders failures and streams', () => {
    expect(render({ ...http, status: 0, error: 'refused', resp_decoded: undefined })).toContain('# error: refused');
    const tcp = render({
      id: 3,
      kind: 'tcp',
      host: 'db:5432',
      started_at: 't',
      stream: { client_bytes: 5, server_bytes: 3, client_messages: 1, server_messages: 1 },
      messages: [
        { from: 'client', t_us: 0, size: 5, data: b64('hello') },
        { from: 'server', t_us: 1500, size: 3, data: b64('hey') },
      ],
    });
    expect(tcp).toContain('TCP db:5432');
    expect(tcp).toContain('→ #1 +0 ms (5 B)\n    hello');
    expect(tcp).toContain('← #2 +2 ms (3 B)\n    hey');
  });
});
