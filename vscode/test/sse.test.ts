import { describe, expect, it } from 'vitest';
import { SseParser } from '../src/sse';

const stream = 'event: exchange_started\ndata: {"id":1}\n\n: keep-alive\n\nevent: exchange\ndata: {"id":1,\ndata: "x":2}\n\ndata: plain\r\n\r\n';

describe('SseParser', () => {
  const want = [
    { event: 'exchange_started', data: '{"id":1}' },
    { event: 'exchange', data: '{"id":1,\n"x":2}' },
    { event: 'message', data: 'plain' },
  ];

  it('parses a whole stream', () => {
    expect(new SseParser().feed(stream)).toEqual(want);
  });

  it.each([1, 2, 3, 7])('gives the same events fed %i characters at a time', (n) => {
    const p = new SseParser();
    const got = [];
    for (let i = 0; i < stream.length; i += n) got.push(...p.feed(stream.slice(i, i + n)));
    expect(got).toEqual(want);
  });

  it('holds an event until its blank line', () => {
    const p = new SseParser();
    expect(p.feed('event: exchange\ndata: {}\n')).toEqual([]);
    expect(p.feed('\n')).toEqual([{ event: 'exchange', data: '{}' }]);
  });

  it('handles a lone CR as a line end', () => {
    expect(new SseParser().feed('data: a\r\rdata: b\r\r\n')).toEqual([
      { event: 'message', data: 'a' },
      { event: 'message', data: 'b' },
    ]);
  });
});
