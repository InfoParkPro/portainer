import { decorateSpans } from './decorateSpans';
import { parseLogLines, stripTimestamp } from './parseDockerLogs';

const [plain, colored] = parseLogLines(
  '2026-12-13T01:02:03Z INFO request served\n2026-12-13T01:02:04Z \u001b[31mERROR\u001b[0m boom\n'
);

it('highlights the first log level token', () => {
  expect(
    decorateSpans(stripTimestamp(plain.spans), '').map((span) => [
      span.text,
      span.highlight,
    ])
  ).toEqual([
    ['INFO', 'info'],
    [' request served', undefined],
  ]);
});

it('keeps the ANSI colors of the spans it splits', () => {
  const spans = decorateSpans(stripTimestamp(colored.spans), '');

  expect(
    spans.map((span) => [span.text, span.highlight, span.fgColor])
  ).toEqual([
    ['ERROR', 'error', 'rgb(128, 0, 0)'],
    [' boom', undefined, undefined],
  ]);
});

it('highlights every search match, over the level highlight', () => {
  const line = parseLogLines('2026-12-13T01:02:03Z WARN warning: warning\n')[0];

  expect(
    decorateSpans(stripTimestamp(line.spans), 'warn').map((span) => [
      span.text,
      span.highlight,
    ])
  ).toEqual([
    ['WARN', 'search'],
    [' ', undefined],
    ['warn', 'search'],
    ['ing: ', undefined],
    ['warn', 'search'],
    ['ing', undefined],
  ]);
});

it('knows the usual level words', () => {
  for (const [word, highlight] of [
    ['DEBUG', 'debug'],
    ['TRACE', 'debug'],
    ['WARNING', 'warning'],
    ['ERR', 'error'],
    ['FATAL', 'error'],
    ['PANIC', 'error'],
  ] as const) {
    const line = parseLogLines(`2026-12-13T01:02:03Z ${word} x\n`)[0];
    expect(decorateSpans(stripTimestamp(line.spans), '')[0].highlight).toBe(
      highlight
    );
  }
});
