import { groupDuplicates, message } from './groupDuplicates';
import { parseLogLines } from './parseDockerLogs';

it('groups consecutive lines with the same message', () => {
  const lines = parseLogLines(
    [
      '2026-12-13T01:02:03Z start',
      '2026-12-13T01:02:04Z retry',
      '2026-12-13T01:02:05Z retry',
      '2026-12-13T01:02:06Z retry',
      '2026-12-13T01:02:07Z done',
      '2026-12-13T01:02:08Z retry',
      '',
    ].join('\n')
  );

  const rows = groupDuplicates(lines);

  expect(
    rows.map((row) =>
      row.kind === 'group'
        ? `group x${row.members.length}: ${message(row.line)}`
        : `line: ${message(row.line)}`
    )
  ).toEqual(['line: start', 'group x3: retry', 'line: done', 'line: retry']);
  expect(rows[1].id).toBe(`group-${lines[1].id}`);
});

it('returns plain rows when nothing repeats', () => {
  const lines = parseLogLines(
    '2026-12-13T01:02:03Z a\n2026-12-13T01:02:04Z b\n'
  );
  expect(groupDuplicates(lines).map((row) => row.kind)).toEqual([
    'line',
    'line',
  ]);
});

it('message strips the timestamp', () => {
  const [line] = parseLogLines('2026-12-13T01:02:03.123456789Z hello world\n');
  expect(message(line)).toBe('hello world');
});
