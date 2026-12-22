import { describe, expect, it } from 'vitest';
import { defaultAddrs, dialAddr, guiUrl, isLoopbackHost, nonLoopback, parseAddrs, portOf, splitHostPort } from '../src/addrs';

// What `run --addr-file` writes (docs/ci.md, "The address file").
const file = {
  proxy: '127.0.0.1:53211',
  proxy_url: 'http://127.0.0.1:53211',
  socks5_url: 'socks5h://127.0.0.1:53211',
  api: '127.0.0.1:53212',
  api_url: 'http://127.0.0.1:53212',
  ca_dir: '/tmp/peeling-machine-ca-1234',
  ca_cert: '/tmp/peeling-machine-ca-1234/ca.crt',
  ca_bundle: '/tmp/peeling-machine-ca-1234/ca-bundle.pem',
  token_file: '/tmp/peeling-machine-ca-1234/api-token',
  pid: 4242,
};

describe('parseAddrs', () => {
  it('reads the documented file', () => {
    expect(parseAddrs(JSON.stringify(file), 'pm.json')).toEqual(file);
  });

  it('ignores fields it does not know and reads a file without an API', () => {
    const { api, api_url, token_file, ...noApi } = file;
    void api;
    void api_url;
    void token_file;
    const a = parseAddrs(JSON.stringify({ ...noApi, future: { x: 1 } }), 'pm.json');
    expect(a.api_url).toBeUndefined();
    expect(a).not.toHaveProperty('future');
  });

  it.each([
    ['not JSON', '{', /not JSON/],
    ['an array', '[]', /not a JSON object/],
    ['no proxy', JSON.stringify({ ...file, proxy: '' }), /no proxy address/],
    ['no CA', JSON.stringify({ ...file, ca_cert: undefined }), /no CA/],
    ['a number for a string', JSON.stringify({ ...file, api: 9090 }), /"api" is not a string/],
    ['a bad pid', JSON.stringify({ ...file, pid: -1 }), /pid/],
    ['an https API', JSON.stringify({ ...file, api_url: 'https://127.0.0.1:1' }), /api_url/],
    ['a non-URL proxy', JSON.stringify({ ...file, proxy_url: '127.0.0.1:1' }), /proxy_url/],
    ['an API without a token file', JSON.stringify({ ...file, token_file: '' }), /token file/],
  ])('refuses %s', (_name, text, msg) => {
    expect(() => parseAddrs(text, 'pm.json')).toThrow(msg);
  });

  it('names the file in errors', () => {
    expect(() => parseAddrs('{', '/x/pm.json')).toThrow(/^\/x\/pm\.json: /);
  });
});

describe('addresses', () => {
  it('splits host and port like Go', () => {
    expect(splitHostPort('127.0.0.1:80')).toEqual({ host: '127.0.0.1', port: '80' });
    expect(splitHostPort('[::1]:9090')).toEqual({ host: '::1', port: '9090' });
    expect(splitHostPort(':8080')).toEqual({ host: '', port: '8080' });
    expect(splitHostPort('nope')).toBeUndefined();
    expect(portOf('[::1]:9090')).toBe('9090');
  });

  it('dials wildcards on 127.0.0.1 (proxyenv.DialAddr)', () => {
    expect(dialAddr('0.0.0.0:8080')).toBe('127.0.0.1:8080');
    expect(dialAddr('[::]:8080')).toBe('127.0.0.1:8080');
    expect(dialAddr(':8080')).toBe('127.0.0.1:8080');
    expect(dialAddr('[::1]:8080')).toBe('[::1]:8080');
    expect(dialAddr('192.168.1.2:8080')).toBe('192.168.1.2:8080');
  });

  it('describes the default instance like proxyenv.NewAddrs', () => {
    const a = defaultAddrs('127.0.0.1:8080', '127.0.0.1:9090', '/home/u/.peeling-machine');
    expect(a).toMatchObject({
      proxy_url: 'http://127.0.0.1:8080',
      api_url: 'http://127.0.0.1:9090',
      ca_cert: '/home/u/.peeling-machine/ca.crt',
      token_file: '/home/u/.peeling-machine/api-token',
    });
  });

  it.each(['localhost', 'LOCALHOST.', 'app.localhost', '127.0.0.1', '127.1.2.3', '::1', '[::1]', '0:0:0:0:0:0:0:1', '::ffff:127.0.0.1'])(
    '%s is loopback',
    (h) => expect(isLoopbackHost(h)).toBe(true),
  );

  it.each(['0.0.0.0', '192.168.1.2', '10.0.0.1', '127.0.0.256', 'example.com', 'localhost.example.com', '::', '::ffff:10.0.0.1'])(
    '%s is not loopback',
    (h) => expect(isLoopbackHost(h)).toBe(false),
  );

  it('lists the addresses that leave the machine', () => {
    expect(nonLoopback(file)).toEqual([]);
    expect(nonLoopback({ ...file, api_url: 'http://192.168.1.2:9090' })).toEqual(['http://192.168.1.2:9090']);
    expect(nonLoopback({ ...file, proxy_url: 'http://[::1]:1', api_url: 'http://localhost:2' })).toEqual([]);
  });
});

describe('guiUrl', () => {
  it.each(['host:*.example.com status:4xx,5xx', 'a&b=c #x 100%', 'path:/a+b', 'ünï'])('keeps %j intact in ?q=', (q) => {
    const u = new URL(guiUrl('http://127.0.0.1:9090', q));
    expect(u.pathname).toBe('/');
    expect(u.searchParams.get('q')).toBe(q);
  });

  it('is the bare GUI address without a filter', () => {
    expect(guiUrl('http://127.0.0.1:9090/', '')).toBe('http://127.0.0.1:9090/');
  });
});
