import { getExchangeDecoded } from './api';
import { useLiveFetch } from './liveFetch';
import type { DecodedStream, Exchange } from './types';
import { isDone, kindOf } from './types';

export interface DecodedFramesState {
  data?: DecodedStream; // undefined: no protocol decoder matched (or not fetched yet)
  loading: boolean;
  error?: string;
}

// Fetches the decoded frames (?decode=1) of a tcp exchange: the server runs
// the protocol decoders that match its host on the captured messages.
// Re-fetches as a live stream's messages grow (at most once a second, see
// useLiveFetch) and when it closes; keeps the last result meanwhile.
export function useDecodedFrames(ex: Exchange | undefined): DecodedFramesState {
  const wanted = !!ex && kindOf(ex) === 'tcp' && !ex.stream?.passthrough && !ex.bodies_omitted;
  const key = wanted
    ? `${ex.id}:${ex.state ?? 'done'}:${ex.messages?.length ?? 0}:${ex.stream?.client_bytes ?? 0}:${ex.stream?.server_bytes ?? 0}`
    : null;
  const id = ex?.id ?? null;
  const result = useLiveFetch(id, key, !!ex && !isDone(ex), async (signal) => (await getExchangeDecoded(id!, signal)).decoded);

  if (!key || !ex) return { loading: false };
  const mine = result && result.key.split(':')[0] === String(ex.id) ? result : null;
  const error = mine?.error === undefined ? undefined : mine.error instanceof Error ? mine.error.message : String(mine.error);
  return { data: mine?.data, error, loading: !mine || mine.key !== key };
}
