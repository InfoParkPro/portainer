import { Span } from '@/docker/helpers/logHelper/types';

export type Highlight = 'search' | 'error' | 'warning' | 'info' | 'debug';

export type DecoratedSpan = Span & { highlight?: Highlight };

const LEVEL_PATTERN =
  /\b(TRACE|DEBUG|INFO|NOTICE|WARN(?:ING)?|ERROR|ERR|FATAL|CRIT(?:ICAL)?|PANIC)\b/i;

const LEVEL_HIGHLIGHT: Record<string, Highlight> = {
  TRACE: 'debug',
  DEBUG: 'debug',
  INFO: 'info',
  NOTICE: 'info',
  WARN: 'warning',
  WARNING: 'warning',
  ERROR: 'error',
  ERR: 'error',
  FATAL: 'error',
  CRIT: 'error',
  CRITICAL: 'error',
  PANIC: 'error',
};

type Range = { start: number; end: number; highlight: Highlight };

/**
 * Splits the spans of a line so that every search match and the first log
 * level token get their own span with a highlight, ready to be colored.
 */
export function decorateSpans(spans: Span[], query: string): DecoratedSpan[] {
  const text = spans.map((span) => span.text).join('');
  // search matches come first, so they win over the level token
  const ranges: Range[] = [];

  if (query) {
    const haystack = text.toLowerCase();
    const needle = query.toLowerCase();
    for (
      let at = haystack.indexOf(needle);
      at !== -1;
      at = haystack.indexOf(needle, at + needle.length)
    ) {
      ranges.push({ start: at, end: at + needle.length, highlight: 'search' });
    }
  }

  const level = text.match(LEVEL_PATTERN);
  if (level && level.index !== undefined) {
    ranges.push({
      start: level.index,
      end: level.index + level[0].length,
      highlight: LEVEL_HIGHLIGHT[level[0].toUpperCase()],
    });
  }

  if (!ranges.length) {
    return spans;
  }

  const result: DecoratedSpan[] = [];
  let offset = 0;

  for (const span of spans) {
    const spanStart = offset;
    const spanEnd = offset + span.text.length;
    offset = spanEnd;

    // split points inside this span
    const cuts = new Set<number>([spanStart, spanEnd]);
    for (const range of ranges) {
      for (const bound of [range.start, range.end]) {
        if (bound > spanStart && bound < spanEnd) {
          cuts.add(bound);
        }
      }
    }

    const sorted = [...cuts].sort((a, b) => a - b);
    for (let i = 0; i < sorted.length - 1; i += 1) {
      const [from, to] = [sorted[i], sorted[i + 1]];
      const covering = ranges.find(
        (range) => range.start <= from && range.end >= to
      );
      const piece: DecoratedSpan = {
        ...span,
        text: span.text.slice(from - spanStart, to - spanStart),
      };
      const highlight = covering?.highlight;
      if (highlight) {
        piece.highlight = highlight;
      }
      result.push(piece);
    }
  }

  return result;
}
