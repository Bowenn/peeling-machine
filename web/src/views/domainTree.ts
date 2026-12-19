// Domain-grouped tree: host → path → exchanges (optionally domain → host → …).
// Pure, so grouping, ordering and flattening are unit-tested without a DOM.
import type { Exchange } from '../types';
import { nestKey, stats, treePathKey, type NodeStats } from './exchange';

export type TreeSort = 'first' | 'name' | 'count' | 'last';
export type Kind = 'domain' | 'host' | 'path' | 'leaf';

export interface TNode {
  key: string;
  kind: Kind;
  name: string;
  level: number;
  list: Exchange[];
  stats: NodeStats;
  children: TNode[];
  parent: string | null;
  /** single-exchange path: drawn as one row (node and leaf in one) */
  single?: Exchange;
  e?: Exchange;
}

export interface Row {
  node: TNode;
  open: boolean;
}

export interface TreeOptions {
  /** collapse numeric / uuid / long-hex path segments into ":id" */
  ids: boolean;
  /** group hosts sharing their last two labels under a domain node */
  nest: boolean;
  sort: TreeSort;
}

/**
 * Ordering state that outlives one build. `seq` is the first-seen sequence of
 * every key (append-only), so live traffic never moves an existing row. A sort
 * other than "first" is a snapshot (`rank`) taken when it is picked; keys that
 * appear later go after the ranked ones, in first-seen order.
 */
export interface TreeOrder {
  seq: Map<string, number>;
  snapshot: { sort: TreeSort; rank: Map<string, number> } | null;
}

export const newTreeOrder = (): TreeOrder => ({ seq: new Map(), snapshot: null });

/** Key of the path node (or single-exchange leaf) an exchange belongs to. */
export const pathNodeKey = (e: Exchange, ids: boolean) => `${e.host}|${treePathKey(e, ids)}`;

export function buildTree(exchanges: readonly Exchange[], opt: TreeOptions, ord: TreeOrder): TNode[] {
  const { seq } = ord;
  const byId = [...exchanges].sort((a, b) => a.id - b.id);
  const hosts = new Map<string, Map<string, Exchange[]>>();
  for (const e of byId) {
    if (!seq.has(e.host)) seq.set(e.host, seq.size);
    const pk = treePathKey(e, opt.ids);
    const hk = `${e.host}|${pk}`;
    if (!seq.has(hk)) seq.set(hk, seq.size);
    let paths = hosts.get(e.host);
    if (!paths) hosts.set(e.host, (paths = new Map()));
    const l = paths.get(pk);
    if (l) l.push(e);
    else paths.set(pk, [e]);
  }

  const hostNode = (host: string, level: number, parent: string | null): TNode => {
    const paths = hosts.get(host)!;
    const children: TNode[] = [];
    for (const [pk, list] of paths) {
      const key = `${host}|${pk}`;
      const s = stats(list);
      if (list.length === 1) {
        children.push({ key, kind: 'leaf', name: pk, level: level + 1, list, stats: s, children: [], parent: host, single: list[0], e: list[0] });
      } else {
        const newest = [...list].reverse(); // list is in id order
        children.push({
          key, kind: 'path', name: pk, level: level + 1, list, stats: s, parent: host,
          children: newest.map((e) => ({
            key: `#${e.id}`, kind: 'leaf' as const, name: e.path, level: level + 2, list: [e], stats: stats([e]), children: [], parent: key, e,
          })),
        });
      }
    }
    const all = children.flatMap((c) => c.list);
    return { key: host, kind: 'host', name: host, level, list: all, stats: stats(all), children, parent };
  };

  let top: TNode[] = [];
  if (opt.nest) {
    // group hosts that share the last two labels, only when ≥ 2 hosts do
    const groups = new Map<string, string[]>();
    for (const h of hosts.keys()) {
      const p = nestKey(h);
      if (p == null) continue;
      const g = groups.get(p);
      if (g) g.push(h);
      else groups.set(p, [h]);
    }
    for (const h of hosts.keys()) {
      const p = nestKey(h);
      const g = p == null ? [h] : groups.get(p)!;
      if (p == null || g.length < 2) top.push(hostNode(h, 0, null));
      else if (g[0] === h) {
        const key = `~${p}`;
        if (!seq.has(key)) seq.set(key, seq.get(h)!);
        const kids = g.map((x) => hostNode(x, 1, key));
        const all = kids.flatMap((k) => k.list);
        top.push({ key, kind: 'domain', name: p, level: 0, list: all, stats: stats(all), children: kids, parent: null });
      }
    }
  } else {
    top = [...hosts.keys()].map((h) => hostNode(h, 0, null));
  }

  // ordering: a fresh snapshot when the sort changed (or was reset)
  if (!ord.snapshot || ord.snapshot.sort !== opt.sort) {
    const rank = new Map<string, number>();
    if (opt.sort !== 'first') {
      const score = (n: TNode) => (opt.sort === 'count' ? -n.stats.n : opt.sort === 'last' ? -n.stats.lastMs : 0);
      const walk = (nodes: TNode[]) => {
        const sorted = [...nodes].sort((a, b) => (opt.sort === 'name' ? a.name.localeCompare(b.name) : score(a) - score(b)));
        sorted.forEach((n, i) => rank.set(n.key, i));
        nodes.forEach((n) => n.kind !== 'path' && walk(n.children));
      };
      walk(top);
    }
    ord.snapshot = { sort: opt.sort, rank };
  }
  const rank = ord.snapshot.rank;
  const keyOf = (n: TNode) => (rank.has(n.key) ? rank.get(n.key)! : 1e6 + (seq.get(n.key) ?? 0));
  const order = (nodes: TNode[]) => {
    nodes.sort((a, b) => keyOf(a) - keyOf(b));
    nodes.forEach((n) => n.kind !== 'path' && order(n.children));
  };
  order(top);
  return top;
}

/** Visible rows, depth first. Leaves never open; paths start closed, hosts and domains open. */
export function flattenRows(tree: readonly TNode[], isOpen: (n: TNode) => boolean): Row[] {
  const out: Row[] = [];
  const walk = (nodes: readonly TNode[]) => {
    for (const n of nodes) {
      const o = isOpen(n);
      out.push({ node: n, open: o });
      if (o) walk(n.children);
    }
  };
  walk(tree);
  return out;
}

/** The default open rule, given the user's folded hosts/domains and opened paths. */
export function openRule(closed: ReadonlySet<string>, open: ReadonlySet<string>) {
  return (n: TNode) => (n.kind === 'path' ? open.has(n.key) : n.kind === 'leaf' ? false : !closed.has(n.key));
}
