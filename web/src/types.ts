// Mirrors internal/capture.Exchange — see docs/api.md.
export type HeaderPair = [string, string];

// pending: request forwarded, no response yet; receiving: headers in, body
// streaming; done: finished (successfully or with error).
export type ExchangeState = 'pending' | 'receiving' | 'done';

export interface Exchange {
  id: number;
  started_at: string;
  duration_ms: number;
  scheme: 'http' | 'https';
  method: string;
  host: string;
  path: string;
  req_headers: HeaderPair[];
  req_body?: string;
  req_truncated?: boolean;
  status: number;
  resp_headers?: HeaderPair[];
  resp_body?: string;
  resp_truncated?: boolean;
  error?: string;
  // Absent on servers that predate live exchanges; treat that as 'done'.
  state?: ExchangeState;
  // Stream content types only: [captured bytes so far, ms since started_at].
  resp_timing?: [number, number][];
  replay_of?: number; // set on replays: id of the exchange this one resends
}

// A body with its Content-Encoding undone (GET /api/exchanges/{id}?decode=1).
export interface DecodedBody {
  encoding: string;
  body?: string;
  truncated?: boolean;
  error?: string;
}

export interface DecodedExchange extends Exchange {
  req_decoded?: DecodedBody;
  resp_decoded?: DecodedBody;
}

export function isDone(ex: Exchange): boolean {
  return (ex.state ?? 'done') === 'done';
}

// Body of POST /api/replay — see docs/api.md.
export interface ReplayRequest {
  method: string;
  url: string;
  headers: HeaderPair[];
  body?: string; // base64
  replay_of?: number;
}
