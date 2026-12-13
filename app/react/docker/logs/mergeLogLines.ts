import { compareTimestamps } from './parseDockerLogs';
import { LogLine } from './types';

type MergeResult = {
  lines: LogLine[];
  /** next free line id */
  nextId: number;
};

function withIds(lines: LogLine[], nextId: number): MergeResult {
  return {
    lines: lines.map((line, index) => ({ ...line, id: `${nextId + index}` })),
    nextId: nextId + lines.length,
  };
}

/**
 * Appends the lines newer than the last loaded one. The buffer is trimmed to
 * the window plus the lines the user loaded explicitly, so a busy container
 * cannot grow it without bound.
 */
export function appendLines(
  current: LogLine[],
  incoming: LogLine[],
  extraCount: number,
  lineCount: number,
  nextId: number
): MergeResult {
  const last = current[current.length - 1]?.timestamp;
  const added = incoming.filter(
    (line) =>
      !line.timestamp || !last || compareTimestamps(line.timestamp, last) > 0
  );

  const { lines, nextId: after } = withIds(added, nextId);
  const merged = [...current, ...lines];
  const limit = lineCount + extraCount;

  return {
    lines: merged.length > limit ? merged.slice(merged.length - limit) : merged,
    nextId: after,
  };
}

/**
 * Prepends the lines older than the first loaded one and reports how many
 * were added, so the caller can tell whether even older lines exist.
 */
export function prependLines(
  current: LogLine[],
  incoming: LogLine[],
  nextId: number
): MergeResult & { added: number } {
  const first = current[0]?.timestamp;
  const added = incoming.filter(
    (line) =>
      !line.timestamp || !first || compareTimestamps(line.timestamp, first) < 0
  );

  const { lines, nextId: after } = withIds(added, nextId);

  return { lines: [...lines, ...current], nextId: after, added: added.length };
}
