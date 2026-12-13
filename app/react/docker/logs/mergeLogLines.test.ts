import { appendLines, prependLines } from './mergeLogLines';
import { parseLogLines } from './parseDockerLogs';

const lines = parseLogLines(
  [
    '2026-12-13T01:02:03Z one',
    '2026-12-13T01:02:04Z two',
    '2026-12-13T01:02:05Z three',
    '',
  ].join('\n')
);

describe('appendLines', () => {
  it('adds only the lines newer than the last loaded one and numbers them', () => {
    const incoming = parseLogLines(
      ['2026-12-13T01:02:05Z three', '2026-12-13T01:02:06Z four', ''].join('\n')
    );

    const merged = appendLines(lines, incoming, 0, 100, 7);

    expect(merged.lines.map((line) => line.text)).toEqual([
      '2026-12-13T01:02:03Z one',
      '2026-12-13T01:02:04Z two',
      '2026-12-13T01:02:05Z three',
      '2026-12-13T01:02:06Z four',
    ]);
    expect(merged.lines[3].id).toBe('7');
    expect(merged.nextId).toBe(8);
  });

  it('trims the buffer to the window and the explicitly loaded lines', () => {
    const incoming = parseLogLines(
      ['2026-12-13T01:02:06Z four', '2026-12-13T01:02:07Z five', ''].join('\n')
    );

    const windowOnly = appendLines(lines, incoming, 0, 3, 0);
    expect(windowOnly.lines.map((line) => line.text)).toEqual([
      '2026-12-13T01:02:05Z three',
      '2026-12-13T01:02:06Z four',
      '2026-12-13T01:02:07Z five',
    ]);

    const withExtra = appendLines(lines, incoming, 2, 3, 0);
    expect(withExtra.lines).toHaveLength(5);
  });

  it('accepts everything when the buffer is empty', () => {
    const merged = appendLines([], lines, 0, 100, 0);

    expect(merged.lines.map((line) => line.text)).toEqual(
      lines.map((line) => line.text)
    );
  });
});

describe('prependLines', () => {
  it('adds only the lines older than the first loaded one and counts them', () => {
    const incoming = parseLogLines(
      [
        '2026-12-13T01:02:01Z zero',
        '2026-12-13T01:02:02Z half',
        '2026-12-13T01:02:03Z one',
        '',
      ].join('\n')
    );

    const merged = prependLines(lines, incoming, 10);

    expect(merged.lines.map((line) => line.text)).toEqual([
      '2026-12-13T01:02:01Z zero',
      '2026-12-13T01:02:02Z half',
      '2026-12-13T01:02:03Z one',
      '2026-12-13T01:02:04Z two',
      '2026-12-13T01:02:05Z three',
    ]);
    expect(merged.added).toBe(2);
    expect(merged.nextId).toBe(12);
  });
});
