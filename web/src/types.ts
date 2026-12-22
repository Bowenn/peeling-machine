// Mirrors internal/capture.Exchange — see docs/api.md.
export type HeaderPair = [string, string];

// pending: request forwarded, no response yet; receiving: headers in, body
// streaming; held: paused at a breakpoint (see `hold`); done: finished
// (successfully or with error).
export type ExchangeState = 'pending' | 'receiving' | 'held' | 'done';

export type HoldPhase = 'request' | 'response';
export type HoldOutcome = 'released' | 'edited' | 'timeout' | 'aborted' | 'client_gone';

// A breakpoint hold on an exchange (current one, or finished with outcome).
export interface HoldInfo {
  id: number;
  phase: HoldPhase;
  rule_id: number;
  held_at: string;
  expires_at: string;
}

export interface HoldRecord extends HoldInfo {
  released_at: string;
  outcome: HoldOutcome;
}

// A rewrite rule that changed an exchange, and the action types that took
// effect (see docs/rewrites.md).
export interface RewriteHit {
  rule_id: string;
  name?: string;
  actions: string[];
}

// What an exchange carries: an HTTP request / response, or a stream whose
// traffic is in `messages` (a WebSocket after its handshake, a raw TCP
// stream, UDP datagrams). Absent on servers before A5: read it as 'http'.
export type ExchangeKind = 'http' | 'ws' | 'tcp' | 'udp';
export const EXCHANGE_KINDS: readonly ExchangeKind[] = ['http', 'ws', 'tcp', 'udp'];

export function kindOf(ex: Pick<Exchange, 'kind'>): ExchangeKind {
  return ex.kind ?? 'http';
}

// One WebSocket message or control frame, TCP chunk or UDP datagram.
export interface StreamMessage {
  from: 'client' | 'server';
  t_us: number; // microseconds since started_at
  type?: 'text' | 'binary' | 'close' | 'ping' | 'pong' | string; // WebSocket opcode name
  size: number; // real payload length
  data?: string; // captured payload, base64
  truncated?: boolean; // data is shorter than size
  compressed?: boolean; // permessage-deflate on the wire; data is inflated
  error?: string;
}

// Traffic counts of a stream exchange (everything forwarded, captured or not).
export interface StreamInfo {
  client_bytes: number;
  server_bytes: number;
  client_messages: number;
  server_messages: number;
  sni?: string;
  passthrough?: boolean; // TLS tunneled without decryption
}

export interface Exchange {
  id: number;
  kind?: ExchangeKind;
  started_at: string;
  duration_ms: number;
  scheme: 'http' | 'https' | 'tcp' | 'udp';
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
  imported?: boolean; // added from a HAR file (POST /api/import.har), not captured
  hold?: HoldInfo; // while state is 'held'
  holds?: HoldRecord[]; // finished holds, oldest first
  rewrites?: RewriteHit[]; // rewrite rules that changed this exchange
  // Stream kinds (ws, tcp, udp): messages oldest first (left out with
  // bodies_omitted), cut by the message caps; stream counts everything.
  messages?: StreamMessage[];
  messages_truncated?: boolean;
  stream?: StreamInfo;
  // Set when the snapshot was fetched without bodies (?bodies=0): req_body,
  // resp_body, resp_timing and messages are absent and req_size / resp_size give the
  // captured lengths. The detail pane fetches the full exchange.
  bodies_omitted?: boolean;
  req_size?: number;
  resp_size?: number;
  // Change counter: of two snapshots of one exchange, the higher rev is newer.
  // Absent on servers that predate breakpoints.
  rev?: number;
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
  decoded?: DecodedStream; // tcp only, when a protocol decoder matched (docs/protocols.md)
}

// One field of a decoded frame. value: a number for uint8/16/32, a decimal
// string for uint64, base64 for bytes, text for string, the value for json.
export interface DecodedField {
  name: string;
  type: 'uint8' | 'uint16' | 'uint32' | 'uint64' | 'bytes' | 'string' | 'json' | string;
  offset: number; // in the frame
  size: number;
  value: unknown;
}

// A frame a protocol decoder cut out of one direction's bytes.
export interface DecodedFrame {
  from: 'client' | 'server';
  message: number; // index in messages of the message holding its last byte
  t_us: number;
  offset: number; // in its direction's byte stream
  size: number;
  data?: string; // the frame's bytes, base64
  fields?: DecodedField[];
  error?: string; // not (fully) decoded: data is raw
  incomplete?: boolean; // the bytes end before the frame does
}

export interface DecodedStream {
  client?: string; // the protocol that decoded each direction
  server?: string;
  frames: DecodedFrame[];
  frames_truncated?: boolean;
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

// Breakpoint rule — see docs/api.md "Breakpoints and the hold queue".
export interface BreakpointRule {
  id: number;
  enabled: boolean;
  phase: HoldPhase;
  host?: string;
  path?: string;
  method?: string;
  timeout_ms?: number;
  name?: string;
}

// An item in the hold queue (GET /api/held, /api/held/{id}).
export interface HeldItem {
  id: number;
  exchange_id: number;
  phase: HoldPhase;
  rule_id: number;
  held_at: string;
  expires_at: string;
  method: string;
  url: string;
  status?: number;
  headers: HeaderPair[];
  body?: string; // base64, detail only
  body_size: number;
  body_truncated?: boolean;
  body_complete: boolean;
  body_allowed: boolean;
}

// Body of POST /api/held/{id}/release; absent fields keep what is held.
export interface HoldEdit {
  method?: string;
  url?: string;
  status?: number;
  headers?: HeaderPair[];
  body?: string; // base64
}

export interface HoldResult {
  id: number;
  exchange_id: number;
  phase: HoldPhase;
  outcome: HoldOutcome;
  handed_off: boolean;
}
