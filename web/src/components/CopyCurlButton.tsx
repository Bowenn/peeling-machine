import { useEffect, useState } from 'react';
import { getExchange } from '../api';
import { toCurl } from '../curl';
import type { Exchange } from '../types';

// "Copy as cURL" for the detail pane. The request is fetched again at click
// time, so the body is there even when the list was loaded without bodies.
export function CopyCurlButton({ exchange }: { exchange: Exchange }) {
  const [state, setState] = useState<'idle' | 'copied' | 'error'>('idle');
  const [notes, setNotes] = useState<string[]>([]);
  useEffect(() => {
    setState('idle');
    setNotes([]);
  }, [exchange.id]);

  async function build(): Promise<string> {
    const full = await getExchange(exchange.id).catch(() => exchange);
    const c = toCurl(full);
    setNotes(c.notes);
    return c.command;
  }

  async function copy() {
    try {
      // Safari only allows clipboard writes inside the click; a promised
      // ClipboardItem keeps it there while the request loads.
      if (typeof ClipboardItem !== 'undefined' && navigator.clipboard?.write) {
        const blob = build().then((t) => new Blob([t], { type: 'text/plain' }));
        await navigator.clipboard.write([new ClipboardItem({ 'text/plain': blob })]);
      } else {
        await navigator.clipboard.writeText(await build());
      }
      setState('copied');
    } catch {
      // No clipboard access (e.g. not a secure context): show it to copy by hand.
      const text = await build().catch(() => '');
      if (text) window.prompt('Copy the cURL command:', text);
      setState(text ? 'idle' : 'error');
    }
    window.setTimeout(() => setState('idle'), 2500);
  }

  const label = state === 'copied' ? '✓ Copied' : state === 'error' ? 'Copy failed' : 'Copy as cURL';
  return (
    <button
      className="btn"
      onClick={() => void copy()}
      title={notes.length ? notes.join('\n') : 'Copy this request as a curl command (bash / zsh)'}
    >
      {label}
      {state === 'copied' && notes.length > 0 && ' (see note)'}
    </button>
  );
}
