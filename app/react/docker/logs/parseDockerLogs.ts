import { formatLogs } from '@/docker/helpers/logHelper';
import { Span } from '@/docker/helpers/logHelper/types';

import { LogLine } from './types';

const TIMESTAMP_PATTERN =
  /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})/;

/**
 * Removes the 8-byte stream headers of the Docker multiplexed log stream.
 * TTY containers log raw text, which is returned unchanged.
 */
export function demuxDockerStream(buffer: ArrayBuffer, tty: boolean): string {
  const bytes = new Uint8Array(buffer);
  const decoder = new TextDecoder();

  if (tty) {
    return decoder.decode(bytes);
  }

  const view = new DataView(buffer);
  let result = '';
  let offset = 0;

  while (offset + 8 <= bytes.length) {
    const size = view.getUint32(offset + 4);
    offset += 8;

    const end = Math.min(offset + size, bytes.length);
    // a frame may end in the middle of a multibyte character
    result += decoder.decode(bytes.subarray(offset, end), { stream: true });
    offset = end;
  }

  return result + decoder.decode();
}

/**
 * Splits a demuxed log stream into lines, keeping the ANSI colors as spans
 * and the Docker timestamp of every line.
 */
export function parseLogLines(raw: string): LogLine[] {
  const lines: LogLine[] = [];

  for (const formatted of formatLogs(raw, { withTimestamps: true })) {
    const timestamp = formatted.line.match(TIMESTAMP_PATTERN)?.[0];

    lines.push({
      id: `${timestamp ?? ''}-${lines.length}`,
      timestamp,
      text: formatted.line,
      spans: formatted.spans,
    });
  }

  return lines;
}

/**
 * Returns the spans without the Docker timestamp, for the display without
 * timestamps.
 */
export function stripTimestamp(spans: Span[]): Span[] {
  if (!spans.length) {
    return spans;
  }

  const timestamp = spans[0].text.match(TIMESTAMP_PATTERN)?.[0];
  if (!timestamp) {
    return spans;
  }

  const [first, ...rest] = spans;
  if (first.text.length <= timestamp.length) {
    return rest;
  }

  return [{ ...first, text: first.text.slice(timestamp.length + 1) }, ...rest];
}

/**
 * Converts an RFC 3339 timestamp into unix nanoseconds; NaN when the
 * timestamp is missing or malformed.
 */
export function toUnixNanos(timestamp?: string): number {
  if (!timestamp) {
    return NaN;
  }
  const match = timestamp.match(
    /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})(?:\.(\d{1,9}))?(Z|[+-]\d{2}:\d{2})$/
  );
  if (!match) {
    return NaN;
  }

  const [, seconds, fraction = '', zone] = match;
  return (
    Date.parse(`${seconds}${zone}`) * 1e6 + Number(fraction.padEnd(9, '0'))
  );
}

/**
 * Formats unix nanoseconds the way Docker's since/until parameters accept
 * them: seconds and nanoseconds.
 */
export function fromUnixNanos(nanos: number): string {
  const seconds = Math.floor(nanos / 1e9);
  return `${seconds}.${String(nanos - seconds * 1e9).padStart(9, '0')}`;
}

/**
 * Compares two Docker timestamps: negative when a is older than b. Docker
 * trims trailing zeros of the fraction, so the fractions are padded before
 * a string comparison.
 */
export function compareTimestamps(a: string, b: string): number {
  return normalizeTimestamp(a).localeCompare(normalizeTimestamp(b));
}

function normalizeTimestamp(timestamp: string): string {
  const match = timestamp.match(
    /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})(?:\.(\d{1,9}))?(Z|[+-]\d{2}:\d{2})$/
  );
  if (!match) {
    return timestamp;
  }

  const [, seconds, fraction = '', zone] = match;
  return `${seconds}.${fraction.padEnd(9, '0')}${zone}`;
}
