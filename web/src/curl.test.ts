import { execFile, execFileSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { describe, expect, it } from 'vitest';
import { MAX_INLINE_BINARY, printfFormat, shellQuote, toCurl } from './curl';
import type { HeaderPair } from './types';

const b64 = (b: Uint8Array | string) =>
  Buffer.from(typeof b === 'string' ? new TextEncoder().encode(b) : b).toString('base64');

function ex(over: Partial<Parameters<typeof toCurl>[0]> = {}): Parameters<typeof toCurl>[0] {
  return {
    method: 'GET',
    scheme: 'https',
    host: 'api.example.com',
    path: '/v1/items?a=1&b=two',
    req_headers: [
      ['User-Agent', 'test/1'],
      ['Accept', '*/*'],
    ],
    ...over,
  };
}

// Runs the command in a real shell with curl replaced by a function that
// prints its arguments (NUL-separated), a 0x01 marker, then its stdin: what
// curl would have received.
const shells = ['/bin/bash', '/bin/zsh'].filter((s) => existsSync(s));

function runIn(shell: string, command: string): { args: string[]; stdin: Uint8Array } {
  const script = `curl() { for a in "$@"; do printf '%s\\0' "$a"; done; printf '\\001'; cat; }\n${command}\n`;
  const out = execFileSync(shell, ['-c', script], { input: '' });
  const cut = out.indexOf(1);
  const args = out.subarray(0, cut).toString('utf8').split('\0');
  args.pop(); // after the last NUL
  return { args, stdin: new Uint8Array(out.subarray(cut + 1)) };
}

function argsOf(command: string) {
  const runs = shells.map((s) => runIn(s, command));
  for (const r of runs.slice(1)) expect(r).toEqual(runs[0]);
  return runs[0];
}

describe('shellQuote', () => {
  it('leaves safe words alone and single-quotes the rest', () => {
    expect(shellQuote('POST')).toBe('POST');
    expect(shellQuote('')).toBe("''");
    expect(shellQuote('a b')).toBe("'a b'");
    expect(shellQuote("it's")).toBe("'it'\\''s'");
    expect(shellQuote('line1\nline2')).toBe("$'line1\\nline2'");
  });

  it.runIf(shells.length > 0)('round-trips awkward strings through the shell', () => {
    const cases = [
      "it's",
      '"double" and \'single\'',
      'line1\nline2\r\n\ttabbed',
      'back\\slash \\n literal',
      '$HOME `id` $(id) !event *glob ?',
      'ünïcödé ✓ 😀',
      "'",
      "''",
      '\\',
      "\\'",
      ';|&<>(){}[]#~',
    ];
    const { args } = argsOf(`curl ${cases.map(shellQuote).join(' ')}`);
    expect(args).toEqual(cases);
  });
});

describe('toCurl', () => {
  it('builds a plain GET', () => {
    const { command, notes } = toCurl(ex());
    expect(command).toBe(
      "curl 'https://api.example.com/v1/items?a=1&b=two' \\\n  -H 'User-Agent: test/1' \\\n  -H 'Accept: */*'",
    );
    expect(notes).toEqual([]);
  });

  it('chooses -X only when curl would pick another method', () => {
    const body = b64('x');
    expect(toCurl(ex({ method: 'POST', req_body: body })).command).not.toContain('-X');
    expect(toCurl(ex({ method: 'PUT', req_body: body })).command).toContain('-X PUT');
    expect(toCurl(ex({ method: 'POST' })).command).toContain('-X POST');
    expect(toCurl(ex({ method: 'GET', req_body: body })).command).toContain('-X GET');
    const head = toCurl(ex({ method: 'HEAD' })).command;
    expect(head).toContain('--head');
    expect(head).not.toContain('-X');
  });

  it('leaves out hop-by-hop headers, Content-Length, Host and headers named in Connection', () => {
    const headers: HeaderPair[] = [
      ['User-Agent', 'u'],
      ['Accept', 'a'],
      ['Connection', 'keep-alive, X-Private-Hop'],
      ['Keep-Alive', 'timeout=5'],
      ['Proxy-Authorization', 'Basic eA=='],
      ['Proxy-Connection', 'keep-alive'],
      ['Transfer-Encoding', 'chunked'],
      ['TE', 'trailers'],
      ['Upgrade', 'h2c'],
      ['Content-Length', '3'],
      ['Host', 'api.example.com'],
      ['X-Private-Hop', '1'],
      ['Authorization', 'Bearer kept'],
      ['X-Empty', ''],
    ];
    const { args } = argsOf(toCurl(ex({ req_headers: headers })).command);
    const hs = args.filter((_, i) => args[i - 1] === '-H');
    expect(hs).toEqual(['User-Agent: u', 'Accept: a', 'Authorization: Bearer kept', 'X-Empty;']);
  });

  it('stops curl adding User-Agent and Accept the request did not have', () => {
    const { args } = argsOf(toCurl(ex({ req_headers: [['X-A', '1']] })).command);
    expect(args.filter((_, i) => args[i - 1] === '-H')).toEqual(['X-A: 1', 'User-Agent:', 'Accept:']);
  });

  it('adds --compressed for an encoded Accept-Encoding, --globoff and --path-as-is when needed', () => {
    const c = toCurl(
      ex({ path: '/a/../b/[1]?q={x}', req_headers: [['User-Agent', 'u'], ['Accept', 'a'], ['Accept-Encoding', 'gzip, br']] }),
    ).command;
    expect(c).toContain('--compressed');
    expect(c).toContain('--globoff');
    expect(c).toContain('--path-as-is');
    expect(toCurl(ex()).command).not.toMatch(/--compressed|--globoff|--path-as-is/);
  });

  it.runIf(shells.length > 0)('passes text bodies with quotes and newlines exactly', () => {
    const body = '{"name": "it\'s \\"x\\"",\n "note": "line\\nnext"}\n\ttrailing $HOME `id`';
    const { args, stdin } = argsOf(
      toCurl(ex({ method: 'POST', req_body: b64(body), req_headers: [['Content-Type', 'application/json']] })).command,
    );
    expect(args[0]).toBe('https://api.example.com/v1/items?a=1&b=two');
    expect(args[args.indexOf('--data-raw') + 1]).toBe(body);
    expect(args).not.toContain('--data-binary');
    expect(stdin.length).toBe(0);
  });

  it.runIf(shells.length > 0)('never lets a text body starting with @ name a local file', () => {
    for (const body of ['@/etc/passwd', '@-', "@it's a file"]) {
      const { args, stdin } = argsOf(toCurl(ex({ method: 'POST', req_body: b64(body) })).command);
      expect(args).not.toContain('--data-binary');
      expect(args).not.toContain('-d');
      expect(args[args.indexOf('--data-raw') + 1]).toBe(body);
      expect(stdin.length).toBe(0);
    }
  });

  it.runIf(shells.length > 0 && existsSync('/usr/bin/curl'))(
    'sends a @/etc/passwd body verbatim with the real curl',
    async () => {
      let got = '';
      const server = createServer((req, res) => {
        const chunks: Buffer[] = [];
        req.on('data', (c: Buffer) => chunks.push(c));
        req.on('end', () => {
          got = Buffer.concat(chunks).toString('utf8');
          res.end('ok');
        });
      });
      await new Promise<void>((r) => server.listen(0, '127.0.0.1', r));
      try {
        const { port } = server.address() as AddressInfo;
        const { command } = toCurl(
          ex({ method: 'POST', scheme: 'http', host: `127.0.0.1:${port}`, path: '/', req_body: b64('@/etc/passwd') }),
        );
        for (const shell of shells) {
          got = '';
          await new Promise<void>((resolve, reject) =>
            execFile(
              shell,
              ['-c', `PATH=/usr/bin:/bin; ${command} --silent --show-error --noproxy '*' --max-time 10`],
              (err) => (err ? reject(err) : resolve()),
            ),
          );
          expect(got).toBe('@/etc/passwd');
        }
      } finally {
        server.close();
      }
    },
  );

  it.runIf(shells.length > 0)('pipes binary bodies byte for byte', () => {
    const bytes = new Uint8Array([0, 1, 2, 0x25, 0x27, 0x5c, 0x0a, 0x7f, 0x80, 0xff, 0x41, 0x30, 0x31, 0x32]);
    const { command, notes } = toCurl(ex({ method: 'PUT', req_body: b64(bytes) }));
    expect(command.startsWith('printf ')).toBe(true);
    expect(notes[0]).toMatch(/binary body is piped/);
    const { args, stdin } = argsOf(command);
    expect(args[args.indexOf('--data-binary') + 1]).toBe('@-');
    expect(Array.from(stdin)).toEqual(Array.from(bytes));
  });

  it('treats UTF-8 with control bytes as binary, and invalid UTF-8 too', () => {
    expect(toCurl(ex({ method: 'POST', req_body: b64('a\u0000b') })).command).toContain('@-');
    expect(toCurl(ex({ method: 'POST', req_body: b64(new Uint8Array([0xc3, 0x28])) })).command).toContain('@-');
    expect(toCurl(ex({ method: 'POST', req_body: b64('tab\tand\r\nnewline') })).command).not.toContain('@-');
  });

  it('does not inline huge binary bodies, and says so', () => {
    const big = new Uint8Array(MAX_INLINE_BINARY + 1);
    const { command, notes } = toCurl(ex({ method: 'POST', req_body: b64(big) }));
    expect(command).toContain('--data-binary @body.bin');
    expect(command.startsWith('printf')).toBe(false);
    expect(notes[0]).toMatch(/too large to inline/);
  });

  it('notes a truncated body', () => {
    const { notes } = toCurl(ex({ method: 'POST', req_body: b64('abcd'), req_truncated: true }));
    expect(notes).toEqual([expect.stringMatching(/first 4 bytes/)]);
  });

  it('quotes odd URLs and methods', () => {
    const { args } = argsOf(toCurl(ex({ method: 'PURGE', path: "/it's?x='1'&y=$z" })).command);
    expect(args[0]).toBe("https://api.example.com/it's?x='1'&y=$z");
    expect(args[args.indexOf('-X') + 1]).toBe('PURGE');
  });
});

describe('printfFormat', () => {
  it('escapes everything a format string or the shell would interpret', () => {
    expect(printfFormat(new TextEncoder().encode("a%b'c\\d"))).toBe("'a%%b\\047c\\134d'");
    expect(printfFormat(new Uint8Array([0, 255]))).toBe("'\\000\\377'");
  });
});
