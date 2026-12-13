import { LogLine } from './types';

export type LogViewerRow =
  | { kind: 'line'; id: string; line: LogLine }
  | { kind: 'group'; id: string; line: LogLine; members: LogLine[] };

/**
 * Groups runs of consecutive lines with the same message (the timestamp is
 * ignored) so the viewer can show them as one line with a count.
 */
export function groupDuplicates(lines: LogLine[]): LogViewerRow[] {
  const rows: LogViewerRow[] = [];

  for (const line of lines) {
    const previous = rows[rows.length - 1];
    if (previous && message(previous.line) === message(line)) {
      if (previous.kind === 'group') {
        previous.members.push(line);
      } else {
        rows[rows.length - 1] = {
          kind: 'group',
          id: `group-${previous.id}`,
          line: previous.line,
          members: [previous.line, line],
        };
      }
    } else {
      rows.push({ kind: 'line', id: line.id, line });
    }
  }

  return rows;
}

/** The message of a line: the text without the Docker timestamp. */
export function message(line: LogLine) {
  return line.timestamp
    ? line.text.slice(line.timestamp.length + 1)
    : line.text;
}
