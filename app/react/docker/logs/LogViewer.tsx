import clsx from 'clsx';
import { memo, useEffect, useRef } from 'react';

import { stripTimestamp } from './parseDockerLogs';
import { LogLine } from './types';

type Props = {
  lines: LogLine[];
  displayTimestamps: boolean;
  wrapLines: boolean;
  /** stick to the bottom while new lines arrive, until the user scrolls up */
  autoScroll: boolean;
  selectedIds: Set<string>;
  onToggleSelect: (id: string) => void;
  emptyMessage: string;
};

const LogViewerLine = memo(function LogViewerLine({
  line,
  displayTimestamps,
  selected,
  onClick,
}: {
  line: LogLine;
  displayTimestamps: boolean;
  selected: boolean;
  onClick: () => void;
}) {
  const spans = displayTimestamps ? line.spans : stripTimestamp(line.spans);

  return (
    // content-visibility keeps the browser from rendering the thousands of
    // lines that are outside the viewport
    <div
      className="line log_viewer_line"
      onClick={onClick}
      role="presentation"
      data-cy="log-viewer-line"
    >
      <p className={clsx('inner_line', selected && 'line_selected')}>
        {spans.map((span, index) => (
          <span
            key={index}
            style={{
              color: span.fgColor,
              backgroundColor: span.bgColor,
              fontWeight: span.fontWeight,
            }}
          >
            {span.text}
          </span>
        ))}
      </p>
    </div>
  );
});

export function LogViewer({
  lines,
  displayTimestamps,
  wrapLines,
  autoScroll,
  selectedIds,
  onToggleSelect,
  emptyMessage,
}: Props) {
  const ref = useRef<HTMLDivElement>(null);
  const pinnedRef = useRef(true);

  useEffect(() => {
    if (autoScroll && pinnedRef.current && ref.current) {
      ref.current.scrollTop = ref.current.scrollHeight;
    }
  }, [lines, autoScroll]);

  return (
    <div
      ref={ref}
      className={clsx('log_viewer', wrapLines && 'wrap_lines')}
      style={{ height: '100%' }}
      onScroll={(e) => {
        const element = e.currentTarget;
        pinnedRef.current =
          element.scrollHeight - element.scrollTop - element.clientHeight < 40;
      }}
      data-cy="log-viewer"
    >
      {lines.map((line) => (
        <LogViewerLine
          key={line.id}
          line={line}
          displayTimestamps={displayTimestamps}
          selected={selectedIds.has(line.id)}
          onClick={() => onToggleSelect(line.id)}
        />
      ))}
      {lines.length === 0 && (
        <div className="line">
          <p className="inner_line">{emptyMessage}</p>
        </div>
      )}
    </div>
  );
}
