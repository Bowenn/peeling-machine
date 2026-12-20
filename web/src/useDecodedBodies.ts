import { getExchangeDecoded } from './api';
import { findHeader, hasContentCoding } from './body';
import { useLiveFetch } from './liveFetch';
import type { DecodedExchange, Exchange } from './types';
import { isDone } from './types';

export interface DecodedState {
  data?: DecodedExchange; // latest decoded detail for this exchange (may lag a live update)
  loading: boolean;
  error?: string;
}

function needsDecode(ex: Exchange): boolean {
  return (
    (!!ex.req_body && hasContentCoding(findHeader(ex.req_headers, 'content-encoding'))) ||
    (!!ex.resp_body && hasContentCoding(findHeader(ex.resp_headers, 'content-encoding')))
  );
}

// Fetches the server-decoded bodies (?decode=1) for an exchange whose
// request or response has a Content-Encoding. Re-fetches when a live
// exchange's captured bodies grow (at most once a second, see useLiveFetch)
// or it finishes; keeps showing the last result for the same exchange while
// a re-fetch is in flight.
export function useDecodedBodies(ex: Exchange | undefined): DecodedState {
  const key =
    ex && needsDecode(ex)
      ? `${ex.id}:${ex.state ?? 'done'}:${ex.req_body?.length ?? 0}:${ex.resp_body?.length ?? 0}`
      : null;
  const id = ex?.id ?? null;
  const result = useLiveFetch<DecodedExchange>(id, key, !!ex && !isDone(ex), (signal) =>
    getExchangeDecoded(id!, signal),
  );

  if (!key || !ex) return { loading: false };
  const mine = result && result.key.split(':')[0] === String(ex.id) ? result : null;
  const error = mine?.error === undefined ? undefined : mine.error instanceof Error ? mine.error.message : String(mine.error);
  return { data: mine?.data, error, loading: !mine || mine.key !== key };
}
