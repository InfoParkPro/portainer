import {
  compareTimestamps,
  demuxDockerStream,
  parseLogLines,
  stripTimestamp,
} from './parseDockerLogs';

function frame(stream: number, payload: Uint8Array): Uint8Array {
  const bytes = new Uint8Array(8 + payload.length);
  bytes[0] = stream;
  new DataView(bytes.buffer).setUint32(4, payload.length);
  bytes.set(payload, 8);
  return bytes;
}

function concat(...chunks: Uint8Array[]) {
  const bytes = new Uint8Array(chunks.reduce((sum, c) => sum + c.length, 0));
  let offset = 0;
  for (const chunk of chunks) {
    bytes.set(chunk, offset);
    offset += chunk.length;
  }
  return bytes.buffer;
}

function encode(text: string) {
  return new TextEncoder().encode(text);
}

describe('demuxDockerStream', () => {
  it('strips the headers, also when a line spans two frames', () => {
    const buffer = concat(
      frame(1, encode('first\nsec')),
      frame(2, encode('ond\nthird\n')),
      frame(1, new Uint8Array())
    );

    expect(demuxDockerStream(buffer, false)).toBe('first\nsecond\nthird\n');
  });

  it('keeps multibyte characters split over two frames', () => {
    const accented = encode('h\u00e9llo\n');
    const buffer = concat(
      frame(1, accented.slice(0, 2)),
      frame(1, accented.slice(2))
    );

    expect(demuxDockerStream(buffer, false)).toBe('h\u00e9llo\n');
  });

  it('returns tty streams unchanged', () => {
    expect(demuxDockerStream(concat(encode('plain\ntext\n')), true)).toBe(
      'plain\ntext\n'
    );
  });
});

describe('parseLogLines', () => {
  const raw = [
    '2026-12-13T01:02:03.123456789Z info: started',
    '2026-12-13T01:02:04.000000001Z \u001b[31merror\u001b[0m: boom',
    '',
  ].join('\n');

  it('splits the lines and keeps their timestamps', () => {
    const lines = parseLogLines(raw);

    expect(lines.map((line) => line.timestamp)).toEqual([
      '2026-12-13T01:02:03.123456789Z',
      '2026-12-13T01:02:04.000000001Z',
    ]);
    expect(lines.map((line) => line.id)).toEqual([
      '2026-12-13T01:02:03.123456789Z-0',
      '2026-12-13T01:02:04.000000001Z-1',
    ]);
  });

  it('keeps the colors as spans covering the whole line', () => {
    const [, errorLine] = parseLogLines(raw);

    expect(errorLine.spans.map((span) => span.text).join('')).toBe(
      '2026-12-13T01:02:04.000000001Z error: boom'
    );
    expect(errorLine.spans.map((span) => span.fgColor)).toEqual([
      undefined,
      'rgb(128, 0, 0)',
      undefined,
    ]);
  });
});

describe('stripTimestamp', () => {
  it('removes the timestamp from plain and colored lines', () => {
    const [plain, colored] = parseLogLines(
      '2026-12-13T01:02:03Z plain\n2026-12-13T01:02:04Z \u001b[31mred\u001b[0m\n'
    );

    expect(
      stripTimestamp(plain.spans)
        .map((span) => span.text)
        .join('')
    ).toBe('plain');
    expect(
      stripTimestamp(colored.spans)
        .map((span) => span.text)
        .join('')
    ).toBe('red');
  });

  it('leaves lines without a timestamp alone', () => {
    const [line] = parseLogLines('no timestamp here');

    expect(stripTimestamp(line.spans)).toBe(line.spans);
  });
});

describe('compareTimestamps', () => {
  it('orders timestamps with different fraction lengths', () => {
    expect(
      compareTimestamps('2026-12-13T01:02:03.1Z', '2026-12-13T01:02:03.09Z')
    ).toBeGreaterThan(0);
    expect(
      compareTimestamps(
        '2026-12-13T01:02:03Z',
        '2026-12-13T01:02:03.000000001Z'
      )
    ).toBeLessThan(0);
    expect(
      compareTimestamps('2026-12-13T01:02:03Z', '2026-12-13T01:02:03Z')
    ).toBe(0);
  });
});
