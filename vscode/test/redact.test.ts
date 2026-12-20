import { describe, expect, it } from 'vitest';
import { LineBuffer, redact } from '../src/redact';

const tok = 'a'.repeat(64);

describe('redact', () => {
  it('masks the token, token= values, bearer headers and the token variable', () => {
    expect(redact(`GUI: http://192.168.1.2:9090/?token=${tok}&x=1`)).toBe('GUI: http://192.168.1.2:9090/?token=***&x=1');
    expect(redact(`Authorization: Bearer ${tok}`)).toBe('Authorization: Bearer ***');
    expect(redact(`PEELING_MACHINE_API_TOKEN=${tok}`)).toBe('PEELING_MACHINE_API_TOKEN=***');
    expect(redact(`the token is ${tok}.`, [tok])).toBe('the token is ***.');
  });

  it('leaves ordinary lines alone', () => {
    const l = 'time=… level=INFO msg="peeling-machine starting" proxy=127.0.0.1:53211';
    expect(redact(l, [tok])).toBe(l);
  });
});

describe('LineBuffer', () => {
  it('splits chunks into whole lines', () => {
    const b = new LineBuffer();
    expect(b.push('one\ntw')).toEqual(['one']);
    expect(b.push('o\r\nthree')).toEqual(['two']);
    expect(b.flush()).toEqual(['three']);
    expect(b.flush()).toEqual([]);
  });
});
