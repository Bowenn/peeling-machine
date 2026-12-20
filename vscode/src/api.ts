// A small client for the instance's API (docs/api.md), authenticated with
// the bearer token read from the instance's token file on every request,
// like the MCP server. The token is never logged, stored or put in a URL.
// No vscode import.

import * as fs from 'node:fs/promises';
import * as http from 'node:http';
import { SseEvent, SseParser } from './sse';

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
  ) {
    super(message);
  }
}

export interface Stream {
  close(): void;
}

/** Bodies above this are refused rather than buffered (a list of 200 summaries is far below). */
const maxBody = 64 * 1024 * 1024;

export class ApiClient {
  private readonly base: URL;

  constructor(
    apiUrl: string,
    private readonly tokenFile: string,
    private readonly timeoutMs = 10_000,
  ) {
    this.base = new URL(apiUrl);
    if (this.base.protocol !== 'http:') throw new Error(`${apiUrl}: not an http:// URL`);
  }

  get origin(): string {
    return this.base.origin;
  }

  /** token reads the token file; a short or missing token is an error. */
  async token(): Promise<string> {
    let t: string;
    try {
      t = (await fs.readFile(this.tokenFile, 'utf8')).trim();
    } catch (e) {
      throw new Error(`cannot read the API token (${(e as NodeJS.ErrnoException).code ?? (e as Error).message}): ${this.tokenFile}`);
    }
    if (t.length < 32) throw new Error(`the API token in ${this.tokenFile} is too short`);
    return t;
  }

  url(path: string, query?: Record<string, string | number | undefined>): URL {
    const u = new URL(path, this.base);
    for (const [k, v] of Object.entries(query ?? {})) {
      if (v !== undefined && v !== '') u.searchParams.set(k, String(v));
    }
    return u;
  }

  /** health is GET /api/health (no token); true on "200 ok". */
  async health(): Promise<boolean> {
    try {
      const r = await this.raw('GET', this.url('/api/health'), undefined, undefined, 2000);
      return r.status === 200;
    } catch {
      return false;
    }
  }

  /** publicText is the body of a public endpoint (no token sent), or undefined. */
  async publicText(path: string): Promise<string | undefined> {
    try {
      const r = await this.raw('GET', this.url(path), undefined, undefined, 2000);
      return r.status === 200 ? r.body : undefined;
    } catch {
      return undefined;
    }
  }

  async json<T>(method: string, path: string, query?: Record<string, string | number | undefined>, body?: unknown): Promise<T> {
    const tok = await this.token();
    const r = await this.raw(method, this.url(path, query), tok, body === undefined ? undefined : JSON.stringify(body));
    if (r.status < 200 || r.status > 299) {
      throw new ApiError(`${method} ${path}: ${r.status} ${firstLine(r.body)}`, r.status);
    }
    return (r.body ? JSON.parse(r.body) : undefined) as T;
  }

  private raw(method: string, u: URL, token: string | undefined, body: string | undefined, timeoutMs = this.timeoutMs): Promise<{ status: number; body: string }> {
    return new Promise((resolve, reject) => {
      const headers: http.OutgoingHttpHeaders = { Accept: 'application/json' };
      if (token) headers.Authorization = `Bearer ${token}`;
      if (body !== undefined) {
        headers['Content-Type'] = 'application/json';
        headers['Content-Length'] = Buffer.byteLength(body);
      }
      // A fresh agent: a loopback connection of our own, never a proxy
      // VS Code may have configured for extensions' global agent.
      const req = http.request(u, { method, headers, agent: new http.Agent({ keepAlive: false }), timeout: timeoutMs }, (res) => {
        const chunks: Buffer[] = [];
        let n = 0;
        res.on('data', (c: Buffer) => {
          n += c.length;
          if (n > maxBody) {
            req.destroy(new Error(`${method} ${u.pathname}: answer larger than ${maxBody} bytes`));
            return;
          }
          chunks.push(c);
        });
        res.on('end', () => resolve({ status: res.statusCode ?? 0, body: Buffer.concat(chunks).toString('utf8') }));
        res.on('error', reject);
      });
      req.on('timeout', () => req.destroy(new Error(`${method} ${u.pathname}: no answer within ${timeoutMs} ms`)));
      req.on('error', reject);
      req.end(body);
    });
  }

  /**
   * stream opens an SSE endpoint (/api/stream) with the bearer token.
   * onEnd is called once, with the reason when it ended with an error.
   */
  async stream(path: string, onEvent: (e: SseEvent) => void, onEnd: (err?: Error) => void): Promise<Stream> {
    const tok = await this.token();
    let ended = false;
    const end = (err?: Error) => {
      if (ended) return;
      ended = true;
      onEnd(err);
    };
    const req = http.request(
      this.url(path),
      { method: 'GET', headers: { Accept: 'text/event-stream', Authorization: `Bearer ${tok}` }, agent: new http.Agent({ keepAlive: false }) },
      (res) => {
        if (res.statusCode !== 200) {
          res.resume();
          end(new ApiError(`GET ${path}: ${res.statusCode}`, res.statusCode ?? 0));
          return;
        }
        const p = new SseParser();
        res.setEncoding('utf8');
        res.on('data', (c: string) => {
          for (const e of p.feed(c)) onEvent(e);
        });
        res.on('end', () => end());
        res.on('error', (e) => end(e));
      },
    );
    req.on('error', (e) => end(e));
    req.end();
    return {
      close: () => {
        ended = true;
        req.destroy();
      },
    };
  }
}

function firstLine(s: string): string {
  const l = s.trim().split('\n')[0] ?? '';
  return l.length > 300 ? l.slice(0, 300) + '…' : l;
}
