import { describe, expect, it } from 'vitest';
import { decodedTitle, fieldValueText, frameSummary, visibleFrames } from './frames';
import type { DecodedField, DecodedFrame } from './types';

const fld = (type: string, value: unknown, name = 'f'): DecodedField => ({ name, type, offset: 0, size: 1, value });
const frame = (over: Partial<DecodedFrame>): DecodedFrame => ({ from: 'client', message: 0, t_us: 0, offset: 0, size: 3, ...over });

describe('fieldValueText', () => {
  it('formats each type', () => {
    expect(fieldValueText(fld('uint16', 513))).toBe('513');
    expect(fieldValueText(fld('uint64', '9223372036854775813'))).toBe('9223372036854775813');
    expect(fieldValueText(fld('bytes', btoa('\xde\xad\x00')))).toBe('0xdead00');
    expect(fieldValueText(fld('bytes', ''))).toBe('(empty)');
    expect(fieldValueText(fld('bytes', btoa('abcdef')), 2)).toBe('0x6162… (6 bytes)');
    expect(fieldValueText(fld('string', 'say "hi"'))).toBe('"say \\"hi\\""');
    expect(fieldValueText(fld('json', { a: [1, 2] }))).toBe('{"a":[1,2]}');
    expect(fieldValueText(fld('json', null))).toBe('null');
  });
});

describe('frameSummary', () => {
  it('lists fields, then the error', () => {
    const f = frame({ fields: [fld('uint8', 1, 'op'), fld('string', 'alpha', 'key')] });
    expect(frameSummary(f)).toBe('op=1 key="alpha"');
    expect(frameSummary({ ...f, error: 'field "x": not valid JSON' })).toBe('op=1 key="alpha" · field "x": not valid JSON');
  });
  it('shows the error of a raw frame, or a preview of a framing-only one', () => {
    expect(frameSummary(frame({ error: 'framing: bad length', data: btoa('zz') }))).toBe('framing: bad length');
    expect(frameSummary(frame({ data: btoa('hello') }))).toBe('hello');
    expect(frameSummary(frame({ data: btoa('\x00\x01\x02') }))).toBe('00 01 02');
  });
  it('is cut to max', () => {
    const f = frame({ fields: [fld('string', 'x'.repeat(50), 'long')] });
    expect(frameSummary(f, 10)).toBe('long="xxxx…');
  });
});

describe('visibleFrames and decodedTitle', () => {
  it('filters by sender', () => {
    const fs = [frame({}), frame({ from: 'server' }), frame({})];
    expect(visibleFrames(fs, 'all')).toEqual([0, 1, 2]);
    expect(visibleFrames(fs, 'server')).toEqual([1]);
    expect(visibleFrames(fs, 'client')).toEqual([0, 2]);
  });
  it('names the protocols', () => {
    expect(decodedTitle({ client: 'kv', server: 'kv' })).toBe('kv');
    expect(decodedTitle({ client: 'req', server: 'resp' })).toBe('req ↑ · resp ↓');
    expect(decodedTitle({ server: 'resp' })).toBe('resp ↓');
  });
});
