import { describe, expect, it } from 'vitest';
import { buildTree, flattenRows, newTreeOrder, openRule, type TNode, type TreeOptions } from './domainTree';
import { barKind, nestKey, parentDomain, pathKey, stats } from './exchange';
import { T0, ex } from './testdata';

const FLAT: TreeOptions = { ids: false, nest: false, sort: 'first' };
const names = (nodes: TNode[]) => nodes.map((n) => n.name);

describe('buildTree', () => {
  it('groups host → path → exchanges, newest first', () => {
    const a = ex({ host: 'api.test', path: '/users' });
    const b = ex({ host: 'api.test', path: '/users' });
    const c = ex({ host: 'cdn.test', path: '/app.css' });
    const tree = buildTree([c, b, a], FLAT, newTreeOrder());
    expect(names(tree)).toEqual(['api.test', 'cdn.test']);
    const users = tree[0].children[0];
    expect(users.kind).toBe('path');
    expect(users.stats.n).toBe(2);
    expect(users.children.map((n) => n.e!.id)).toEqual([b.id, a.id]);
    expect(tree[0].stats.n).toBe(2);
  });

  it('draws a single-exchange path as one leaf row', () => {
    const e = ex({ path: '/once' });
    const [host] = buildTree([e], FLAT, newTreeOrder());
    expect(host.children[0].kind).toBe('leaf');
    expect(host.children[0].single).toBe(e);
  });

  it('groups by path without the query string', () => {
    const [host] = buildTree([ex({ path: '/posts?userId=1' }), ex({ path: '/posts?userId=2' })], FLAT, newTreeOrder());
    expect(names(host.children)).toEqual(['/posts']);
    expect(host.children[0].children.map((n) => n.name)).toEqual(['/posts?userId=2', '/posts?userId=1']);
  });

  it('keeps ports apart', () => {
    const tree = buildTree([ex({ host: 'localhost:28101' }), ex({ host: 'localhost:28102' })], FLAT, newTreeOrder());
    expect(names(tree)).toEqual(['localhost:28101', 'localhost:28102']);
  });

  it('collapses ID segments on request', () => {
    const list = [ex({ path: '/users/1' }), ex({ path: '/users/2' }), ex({ path: '/users/me' })];
    expect(names(buildTree(list, FLAT, newTreeOrder())[0].children)).toEqual(['/users/1', '/users/2', '/users/me']);
    expect(names(buildTree(list, { ...FLAT, ids: true }, newTreeOrder())[0].children)).toEqual(['/users/:id', '/users/me']);
  });

  it('nests subdomains under their registrable domain, but never IPs or localhost', () => {
    const list = [
      ex({ host: 'api.github.com' }),
      ex({ host: 'github.com' }),
      ex({ host: 'example.com' }),
      ex({ host: 'localhost:28101' }),
      ex({ host: 'localhost:28102' }),
      ex({ host: '127.0.0.1:28102' }),
    ];
    const tree = buildTree(list, { ...FLAT, nest: true }, newTreeOrder());
    expect(tree.map((n) => [n.kind, n.name])).toEqual([
      ['domain', 'github.com'],
      ['host', 'example.com'],
      ['host', 'localhost:28101'],
      ['host', 'localhost:28102'],
      ['host', '127.0.0.1:28102'],
    ]);
    expect(names(tree[0].children)).toEqual(['api.github.com', 'github.com']);
    expect(tree[0].stats.n).toBe(2);
  });

  it('never re-sorts existing rows as traffic arrives', () => {
    const ord = newTreeOrder();
    const first = [ex({ host: 'b.test' }), ex({ host: 'a.test' })];
    expect(names(buildTree(first, FLAT, ord))).toEqual(['b.test', 'a.test']);
    // a.test gets much busier and a new host arrives: order holds, new host appends
    const more = [...first, ex({ host: 'a.test' }), ex({ host: 'a.test' }), ex({ host: '0.test' })];
    expect(names(buildTree(more, FLAT, ord))).toEqual(['b.test', 'a.test', '0.test']);
  });

  it('applies another sort once, as a snapshot; later hosts append', () => {
    const ord = newTreeOrder();
    const list = [ex({ host: 'b.test' }), ex({ host: 'a.test' }), ex({ host: 'a.test' })];
    expect(names(buildTree(list, { ...FLAT, sort: 'count' }, ord))).toEqual(['a.test', 'b.test']);
    const more = [...list, ex({ host: 'b.test' }), ex({ host: 'b.test' }), ex({ host: 'c.test' })];
    expect(names(buildTree(more, { ...FLAT, sort: 'count' }, ord))).toEqual(['a.test', 'b.test', 'c.test']);
    // picking the sort again takes a fresh snapshot
    ord.snapshot = null;
    expect(names(buildTree(more, { ...FLAT, sort: 'count' }, ord))).toEqual(['b.test', 'a.test', 'c.test']);
    expect(names(buildTree(more, { ...FLAT, sort: 'name' }, ord))).toEqual(['a.test', 'b.test', 'c.test']);
  });
});

describe('flattenRows', () => {
  const list = [ex({ host: 'h.test', path: '/a' }), ex({ host: 'h.test', path: '/a' }), ex({ host: 'h.test', path: '/b' })];
  const tree = buildTree(list, FLAT, newTreeOrder());

  it('opens hosts and keeps paths closed by default', () => {
    const rows = flattenRows(tree, openRule(new Set(), new Set()));
    expect(rows.map((r) => r.node.name)).toEqual(['h.test', '/a', '/b']);
    expect(rows.map((r) => r.open)).toEqual([true, false, false]);
  });

  it('shows the exchanges of an opened path and hides a folded host', () => {
    expect(flattenRows(tree, openRule(new Set(), new Set(['h.test|/a']))).length).toBe(5);
    expect(flattenRows(tree, openRule(new Set(['h.test']), new Set(['h.test|/a']))).length).toBe(1);
  });
});

describe('exchange helpers', () => {
  it('counts node badges', () => {
    const s = stats([
      ex({ status: 404 }),
      ex({ status: 503 }),
      ex({ status: 0, error: 'dial tcp: connection refused' }),
      ex({ state: 'pending', status: 0, ms: 9999 }),
      ex({ state: 'held', status: 0, hold: { id: 1, phase: 'request', rule_id: 1, held_at: '', expires_at: '' } }),
      ex({ replay_of: 1, ms: 250 }),
      ex({ rewrites: [{ rule_id: 'rule-1', actions: ['set-header'] }], at: 5000 }),
    ]);
    expect(s).toMatchObject({ n: 7, e4: 1, e5: 1, ee: 1, live: 1, held: 1, rw: 1, rp: 1, maxMs: 250, lastMs: T0 + 5000 });
  });

  it('treats an exchange without state as done (older servers)', () => {
    const e = ex({ ms: 42 });
    delete e.state;
    expect(stats([e]).maxMs).toBe(42);
    expect(stats([e]).live).toBe(0);
  });

  it('picks a bar kind from the status, or the state that replaces it', () => {
    expect(barKind(ex({ status: 201 }))).toBe('c2');
    expect(barKind(ex({ status: 302 }))).toBe('c3');
    expect(barKind(ex({ status: 404 }))).toBe('c4');
    expect(barKind(ex({ status: 500 }))).toBe('c5');
    expect(barKind(ex({ status: 0, error: 'x' }))).toBe('cx');
    expect(barKind(ex({ status: 0, state: 'pending' }))).toBe('pend');
    const hold = { id: 1, rule_id: 1, held_at: '', expires_at: '' };
    expect(barKind(ex({ state: 'held', hold: { ...hold, phase: 'request' } }))).toBe('held');
    expect(barKind(ex({ state: 'held', hold: { ...hold, phase: 'response' } }))).toBe('heldr');
  });

  it('keys paths and domains', () => {
    expect(pathKey('/a/b?x=1', false)).toBe('/a/b');
    expect(pathKey('', false)).toBe('/');
    expect(pathKey('/u/123/o/3f2a1b7c-0d4e-4f5a-9b6c-1d2e3f4a5b6c', true)).toBe('/u/:id/o/:id');
    expect(pathKey('/obj/507f1f77bcf86cd799439011', true)).toBe('/obj/:id');
    expect(parentDomain('api.github.com')).toBe('github.com');
    expect(parentDomain('github.com')).toBeNull();
    expect(nestKey('github.com:443')).toBe('github.com');
    expect(nestKey('localhost:8080')).toBeNull();
    expect(nestKey('10.0.0.1')).toBeNull();
    expect(nestKey('[::1]:9090')).toBeNull();
  });
});
