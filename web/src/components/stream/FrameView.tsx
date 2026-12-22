import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import type * as React from 'react';
import { formatBytes } from '../../body';
import { fieldValueText, frameSummary, visibleFrames } from '../../frames';
import { formatOffset, windowRange, type DirFilter } from '../../stream';
import type { DecodedField, DecodedFrame, DecodedStream } from '../../types';
import { BodyViewer } from '../viewers/BodyViewer';
import { useT } from '../../i18n';

const ROW_H = 24;

interface Props {
  decoded: DecodedStream;
  dir: DirFilter;
  live: boolean;
  startedAt: string;
}

// The frames a protocol decoder made of a tcp stream: a windowed list
// (sender, time, size, fields or error) and the selected frame's fields as
// a table, above its raw bytes. A frame that failed to decode shows the
// error and the bytes; an incomplete one (stream open, ended or capture
// cut) is dimmed.
export function FrameView({ decoded, dir, live, startedAt }: Props) {
  const { t } = useT();
  const frames = decoded.frames;
  const [selected, setSelected] = useState<number | null>(null);
  const rows = useMemo(() => visibleFrames(frames, dir), [frames, dir]);

  const listRef = useRef<HTMLDivElement>(null);
  const [scroll, setScroll] = useState({ top: 0, height: 300 });
  const atEnd = useRef(true);
  useLayoutEffect(() => {
    const el = listRef.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setScroll((s) => ({ ...s, height: el.clientHeight })));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  useLayoutEffect(() => {
    const el = listRef.current;
    if (el && live && atEnd.current) el.scrollTop = el.scrollHeight;
  }, [rows.length, live]);

  const onScroll = (e: React.UIEvent<HTMLDivElement>) => {
    const el = e.currentTarget;
    atEnd.current = el.scrollTop + el.clientHeight >= el.scrollHeight - ROW_H;
    setScroll({ top: el.scrollTop, height: el.clientHeight });
  };
  const onKeyDown = (ev: React.KeyboardEvent) => {
    if (ev.key !== 'ArrowDown' && ev.key !== 'ArrowUp') return;
    ev.preventDefault();
    const at = selected == null ? -1 : rows.indexOf(selected);
    const next = rows[Math.max(0, Math.min(rows.length - 1, at + (ev.key === 'ArrowDown' ? 1 : -1)))];
    if (next == null) return;
    setSelected(next);
    const el = listRef.current;
    const pos = rows.indexOf(next) * ROW_H;
    if (el && (pos < el.scrollTop || pos + ROW_H > el.scrollTop + el.clientHeight)) {
      el.scrollTop = pos - el.clientHeight / 2;
    }
  };

  const [first, end] = windowRange(scroll.top, scroll.height, ROW_H, rows.length);
  const sel: DecodedFrame | undefined = selected != null ? frames[selected] : undefined;

  return (
    <>
      {decoded.frames_truncated && (
        <div className="viewer-notice warn st-notice">{t('stream.frames.truncated', { n: frames.length })}</div>
      )}
      <div className="st-list notype" ref={listRef} onScroll={onScroll} tabIndex={0} onKeyDown={onKeyDown} aria-label={t('stream.frames.label')}>
        {rows.length === 0 ? (
          <div className="dim st-pad">{frames.length ? t('stream.frames.no-match') : live ? t('stream.frames.none-yet') : t('stream.frames.none')}</div>
        ) : (
          <div style={{ height: rows.length * ROW_H, position: 'relative' }}>
            {rows.slice(first, end).map((i, k) => {
              const f = frames[i];
              const cls = f.incomplete ? 'incomplete' : f.error ? 'errored' : '';
              return (
                <button
                  key={i}
                  type="button"
                  tabIndex={-1}
                  className={`st-row ${f.from === 'client' ? 'c' : 's'} ${selected === i ? 'selected' : ''} ${cls}`}
                  style={{ top: (first + k) * ROW_H }}
                  onClick={() => setSelected(i)}
                  title={f.error}
                >
                  <span className="st-arrow" title={f.from === 'client' ? t('stream.arrow.client') : t('stream.arrow.server')}>
                    {f.from === 'client' ? '↑' : '↓'}
                  </span>
                  <span className="st-n">#{i + 1}</span>
                  <span className="st-t">{formatOffset(f.t_us)}</span>
                  <span className="st-size">
                    {formatBytes(f.size)}
                    {f.incomplete && (
                      <span className="st-flag" title={t('stream.frame.incomplete')}>
                        …
                      </span>
                    )}
                  </span>
                  <span className="st-prev">{frameSummary(f)}</span>
                </button>
              );
            })}
          </div>
        )}
      </div>

      {sel && (
        <div className="st-detail">
          <div className="st-detail-head">
            <span className={sel.from === 'client' ? 'st-c' : 'st-s'}>
              {t(sel.from === 'client' ? 'stream.frame.head-client' : 'stream.frame.head-server', { n: selected! + 1 })}
            </span>
            <span>{formatOffset(sel.t_us)}</span>
            <span>{formatBytes(sel.size)}</span>
            <span title={t('stream.frame.offset-title')}>{t('stream.frame.offset', { offset: sel.offset })}</span>
            <span title={t('stream.frame.message-title')}>{t('stream.frame.message', { message: sel.message + 1 })}</span>
            <button type="button" className="link-btn st-close" onClick={() => setSelected(null)} aria-label={t('stream.frame.close')}>
              ×
            </button>
          </div>
          {sel.error && <div className={`viewer-notice ${sel.incomplete ? '' : 'warn'}`}>{sel.error}</div>}
          {!!sel.fields?.length && <FieldTable fields={sel.fields} />}
          <div className="st-raw-label">{sel.fields?.length ? t('stream.frame.raw-bytes') : t('stream.frame.bytes')}</div>
          <BodyViewer key={selected} headers={undefined} body={sel.data} truncated={false} startedAt={startedAt} live={false} />
        </div>
      )}
    </>
  );
}

function FieldTable({ fields }: { fields: DecodedField[] }) {
  const { t } = useT();
  return (
    <table className="st-fields">
      <thead>
        <tr>
          <th>{t('stream.fields.field')}</th>
          <th>{t('stream.fields.type')}</th>
          <th title={t('stream.fields.offset-title')}>{t('stream.fields.offset')}</th>
          <th>{t('stream.fields.size')}</th>
          <th>{t('stream.fields.value')}</th>
        </tr>
      </thead>
      <tbody>
        {fields.map((f) => (
          <tr key={f.name}>
            <td className="st-f-name">{f.name}</td>
            <td className="st-f-type">{f.type}</td>
            <td className="st-f-num">{f.offset}</td>
            <td className="st-f-num">{f.size}</td>
            <td className="st-f-val">
              {f.type === 'json' && f.value !== null && typeof f.value === 'object' ? (
                <pre>{JSON.stringify(f.value, null, 2)}</pre>
              ) : (
                fieldValueText(f, 256)
              )}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
