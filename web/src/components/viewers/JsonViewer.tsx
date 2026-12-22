import { useMemo, useState } from 'react';
import { copyText } from './copy';
import { TimestampValue } from '../toolbox/InContext';
import { useT } from '../../i18n';

type Json = null | boolean | number | string | Json[] | { [k: string]: Json };

interface Node {
  path: string; // JS-style path, e.g. $.items[0]["content-type"]
  parent: string | null;
  depth: number;
  key: string | null; // property name or array index; null for the root
  value: Json;
  container: 'object' | 'array' | null;
  size: number; // child count for containers
}

const IDENT = /^[A-Za-z_$][A-Za-z0-9_$]*$/;
// Rows rendered at once. A 1 MiB document fully expanded can have tens of
// thousands of nodes; the cap keeps the pane responsive.
const MAX_ROWS = 5000;
const DEFAULT_DEPTH = 2;

function childPath(parent: string, key: string | number): string {
  if (typeof key === 'number') return `${parent}[${key}]`;
  return IDENT.test(key) ? `${parent}.${key}` : `${parent}[${JSON.stringify(key)}]`;
}

function flatten(root: Json): Node[] {
  const out: Node[] = [];
  const walk = (value: Json, path: string, parent: string | null, depth: number, key: string | null) => {
    const container = Array.isArray(value) ? 'array' : value !== null && typeof value === 'object' ? 'object' : null;
    const node: Node = { path, parent, depth, key, value, container, size: 0 };
    out.push(node);
    if (container === 'array') {
      const arr = value as Json[];
      node.size = arr.length;
      arr.forEach((v, i) => walk(v, childPath(path, i), path, depth + 1, String(i)));
    } else if (container === 'object') {
      const obj = value as { [k: string]: Json };
      const keys = Object.keys(obj);
      node.size = keys.length;
      keys.forEach((k) => walk(obj[k], childPath(path, k), path, depth + 1, k));
    }
  };
  walk(root, '$', null, 0, null);
  return out;
}

function primitiveText(v: Json): string {
  return typeof v === 'string' ? JSON.stringify(v) : String(v);
}

function valueClass(v: Json): string {
  if (v === null) return 'jv-null';
  return `jv-${typeof v}`;
}

// bare: no search / expand toolbar (the toolbox's output boxes).
export function JsonViewer({ text, bare = false }: { text: string; bare?: boolean }) {
  const { t } = useT();
  const parsed = useMemo(() => {
    try {
      return { ok: true as const, nodes: flatten(JSON.parse(text) as Json) };
    } catch (e) {
      return { ok: false as const, error: (e as Error).message };
    }
  }, [text]);

  if (!parsed.ok) {
    return (
      <div>
        <div className="viewer-notice">{t('viewer.json.invalid', { error: parsed.error })}</div>
        <pre className="body-pre">{text}</pre>
      </div>
    );
  }
  return <JsonTree nodes={parsed.nodes} bare={bare} />;
}

function JsonTree({ nodes, bare }: { nodes: Node[]; bare: boolean }) {
  const { t } = useT();
  // Paths toggled away from the default (expanded when depth < DEFAULT_DEPTH).
  const [toggled, setToggled] = useState<Set<string>>(() => new Set());
  const [allMode, setAllMode] = useState<'default' | 'expanded' | 'collapsed'>('default');
  const [query, setQuery] = useState('');
  const [copied, setCopied] = useState<'path' | 'value' | null>(null);

  const byPath = useMemo(() => new Map(nodes.map((n) => [n.path, n])), [nodes]);

  // Search: nodes whose key or primitive value contains the query, and the
  // set of their ancestors (force-expanded so every match is visible).
  const search = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return null;
    const matches = new Set<string>();
    const ancestors = new Set<string>();
    for (const n of nodes) {
      const hit =
        (n.key !== null && n.key.toLowerCase().includes(q)) ||
        (n.container === null && primitiveText(n.value).toLowerCase().includes(q)) ||
        n.path.toLowerCase() === q;
      if (!hit) continue;
      matches.add(n.path);
      for (let p = n.parent; p !== null; p = byPath.get(p)?.parent ?? null) {
        if (ancestors.has(p)) break;
        ancestors.add(p);
      }
    }
    return { matches, ancestors };
  }, [query, nodes, byPath]);

  const isExpanded = (n: Node): boolean => {
    if (search?.ancestors.has(n.path)) return true;
    const base = allMode === 'expanded' ? true : allMode === 'collapsed' ? n.depth < 1 : n.depth < DEFAULT_DEPTH;
    return toggled.has(n.path) ? !base : base;
  };

  const visible = useMemo(() => {
    const out: Node[] = [];
    const open = new Map<string, boolean>();
    for (const n of nodes) {
      if (n.parent !== null && !open.get(n.parent)) {
        if (n.container) open.set(n.path, false);
        continue;
      }
      if (n.container) open.set(n.path, isExpanded(n));
      out.push(n);
      if (out.length >= MAX_ROWS) break;
    }
    return out;
  }, [nodes, toggled, allMode, search]);

  const toggle = (path: string) =>
    setToggled((prev) => {
      const next = new Set(prev);
      if (next.has(path)) next.delete(path);
      else next.add(path);
      return next;
    });

  const setAll = (mode: 'expanded' | 'collapsed') => {
    setAllMode(mode);
    setToggled(new Set());
  };

  const copy = async (what: 'path' | 'value', value: string) => {
    if (await copyText(value)) {
      setCopied(what);
      setTimeout(() => setCopied((c) => (c === what ? null : c)), 1200);
    }
  };

  return (
    <div className={bare ? 'json-viewer bare' : 'json-viewer'}>
      {!bare && <div className="viewer-toolbar">
        <input
          className="viewer-search"
          placeholder={t('viewer.json.search')}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
        {search && (
          <span className="dim">
            {t('viewer.json.matches', { n: search.matches.size })}
          </span>
        )}
        <span className="spacer" />
        <button className="btn btn-small" onClick={() => setAll('expanded')}>
          {t('viewer.json.expand-all')}
        </button>
        <button className="btn btn-small" onClick={() => setAll('collapsed')}>
          {t('viewer.json.collapse-all')}
        </button>
        {copied && <span className="copied">{t(copied === 'path' ? 'viewer.json.copied-path' : 'viewer.json.copied-value')}</span>}
      </div>}
      <div className="json-tree mono">
        {visible.map((n) => {
          const expanded = n.container ? isExpanded(n) : false;
          const hit = search?.matches.has(n.path);
          return (
            <div key={n.path} className={`jrow ${hit ? 'jrow-hit' : ''}`} style={{ paddingLeft: n.depth * 16 + 4 }}>
              {n.container ? (
                <button className="jtoggle" onClick={() => toggle(n.path)} aria-label={expanded ? t('viewer.json.collapse') : t('viewer.json.expand')}>
                  {expanded ? '▾' : '▸'}
                </button>
              ) : (
                <span className="jtoggle-spacer" />
              )}
              {n.key !== null && <span className="jkey">{/^\d+$/.test(n.key) && n.parent && byPath.get(n.parent)?.container === 'array' ? n.key : JSON.stringify(n.key)}</span>}
              {n.key !== null && <span className="jcolon">: </span>}
              {n.container ? (
                <span className="jsummary" onClick={() => toggle(n.path)}>
                  {n.container === 'array' ? `[${expanded ? '' : '…'}]` : `{${expanded ? '' : '…'}}`}{' '}
                  <span className="dim">
                    {n.container === 'array' ? t('viewer.json.items', { n: n.size }) : t('viewer.json.keys', { n: n.size })}
                  </span>
                </span>
              ) : (
                <span className={valueClass(n.value)}>
                  <TimestampValue value={n.value}>{primitiveText(n.value)}</TimestampValue>
                </span>
              )}
              <span className="jactions">
                <button className="link-btn" onClick={() => copy('path', n.path)} title={n.path}>
                  {t('viewer.json.copy-path')}
                </button>
                <button
                  className="link-btn"
                  onClick={() =>
                    copy(
                      'value',
                      typeof n.value === 'string' ? n.value : JSON.stringify(n.value, null, 2),
                    )
                  }
                >
                  {t('viewer.json.copy-value')}
                </button>
              </span>
            </div>
          );
        })}
        {visible.length >= MAX_ROWS && (
          <div className="viewer-notice">{t('viewer.json.row-cap', { n: MAX_ROWS })}</div>
        )}
      </div>
    </div>
  );
}
