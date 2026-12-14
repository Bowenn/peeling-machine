import { useEffect, useState } from 'react';
import { getExchangeDecoded } from './api';
import { findHeader, hasContentCoding } from './body';
import type { DecodedExchange, Exchange } from './types';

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
// exchange's captured bodies grow or it finishes; keeps showing the last
// result for the same exchange while a re-fetch is in flight.
export function useDecodedBodies(ex: Exchange | undefined): DecodedState {
  const key =
    ex && needsDecode(ex)
      ? `${ex.id}:${ex.state ?? 'done'}:${ex.req_body?.length ?? 0}:${ex.resp_body?.length ?? 0}`
      : null;
  const [result, setResult] = useState<{ id: number; key: string; data?: DecodedExchange; error?: string } | null>(
    null,
  );

  useEffect(() => {
    if (!key || !ex) return;
    const id = ex.id;
    let cancelled = false;
    getExchangeDecoded(id).then(
      (data) => !cancelled && setResult({ id, key, data }),
      (e: Error) => !cancelled && setResult({ id, key, error: e.message }),
    );
    return () => {
      cancelled = true;
    };
    // ex is read only for its id, which is part of key.
  }, [key]);

  if (!key || !ex) return { loading: false };
  const mine = result && result.id === ex.id ? result : null;
  return { data: mine?.data, error: mine?.error, loading: !mine || mine.key !== key };
}
