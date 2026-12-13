import clsx from 'clsx';
import { ArrowDown } from 'lucide-react';
import { memo, useLayoutEffect, useMemo, useRef, useState } from 'react';

import { decorateSpans } from './decorateSpans';
import { LogViewerRow } from './groupDuplicates';
import { stripTimestamp } from './parseDockerLogs';
import { LogLine } from './types';

export type LogViewerDisplay = {
  showTime: boolean;
  showDates: boolean;
  wrapLines: boolean;
  /** highlights every match of the search */
  query: string;
};

type Props = {
  rows: LogViewerRow[];
  display: LogViewerDisplay;
  selectedIds: Set<string>;
  onClick: (event: React.MouseEvent, row: LogViewerRow) => void;
  onExpandGroup: (groupId: string) => void;
  /** lines that arrived while the user is reading higher up */
  newLines: number;
  onJumpToLatest: () => void;
  onPinnedChange: (pinned: boolean) => void;
  emptyMessage: string;
};

const LineRow = memo(function LineRow({
  id,
  line,
  query,
  selected,
  hovered,
  onHover,
  onClick,
  time,
  after,
  muted,
  testId = 'log-viewer-line',
}: {
  id: string;
  line: LogLine;
  query: string;
  selected: boolean;
  hovered: boolean;
  onHover: (id: string | null) => void;
  onClick: (event: React.MouseEvent) => void;
  time: React.ReactNode;
  after?: React.ReactNode;
  muted: boolean;
  testId?: string;
}) {
  // stripTimestamp and decorateSpans allocate, so they run once per line and
  // query, not on every hover or poll
  const spans = useDecoratedSpans(line, query);

  return (
    <div
      className={clsx(
        'line log_viewer_line',
        selected && 'line_selected',
        hovered && 'line_hovered'
      )}
      onMouseEnter={() => onHover(id)}
      onClick={onClick}
      role="presentation"
      data-cy={testId}
      data-line-id={id}
    >
      {time}
      <span className={clsx('log_message', muted && 'log_message_muted')}>
        {spans.map((span, index) => (
          <span
            key={index}
            className={
              span.highlight && `log_highlight log_highlight-${span.highlight}`
            }
            style={{
              color: span.fgColor,
              backgroundColor: span.bgColor,
              fontWeight: span.fontWeight,
            }}
          >
            {span.text}
          </span>
        ))}
      </span>
      {after}
    </div>
  );
});

function useDecoratedSpans(line: LogLine, query: string) {
  // stripTimestamp and decorateSpans allocate, so they run once per line and
  // query, not on every hover or poll
  return useMemo(
    () => decorateSpans(stripTimestamp(line.spans), query.trim()),
    [line, query]
  );
}

function TimeColumn({
  timestamp,
  showTime,
  showDates,
}: {
  timestamp?: string;
  showTime: boolean;
  showDates: boolean;
}) {
  if (!showTime) {
    return null;
  }

  const date = timestamp ? new Date(timestamp) : null;
  const valid = !!date && !Number.isNaN(date.getTime());

  return (
    <span
      className="log_time"
      title={
        valid
          ? `${date.toISOString().slice(0, 19)}Z${fraction(timestamp)}`
          : timestamp
      }
    >
      {valid ? formatTime(date, showDates) : ''}
    </span>
  );
}

function fraction(timestamp?: string) {
  const match = timestamp?.match(/\.(\d{1,9})/);
  return match ? match[0] : '';
}

function formatTime(date: Date, withDate: boolean) {
  const time = [date.getHours(), date.getMinutes(), date.getSeconds()]
    .map((part) => String(part).padStart(2, '0'))
    .join(':');
  if (!withDate) {
    return time;
  }
  const day = [
    date.getFullYear(),
    String(date.getMonth() + 1).padStart(2, '0'),
    String(date.getDate()).padStart(2, '0'),
  ].join('-');
  return `${day} ${time}`;
}

const LogViewerLine = memo(function LogViewerLine({
  line,
  display,
  selected,
  hovered,
  onHover,
  onClick,
}: {
  line: LogLine;
  display: LogViewerDisplay;
  selected: boolean;
  hovered: boolean;
  onHover: (id: string | null) => void;
  onClick: (event: React.MouseEvent) => void;
}) {
  return (
    <LineRow
      id={line.id}
      line={line}
      query={display.query}
      selected={selected}
      hovered={hovered}
      onHover={onHover}
      onClick={onClick}
      time={
        <TimeColumn
          timestamp={line.timestamp}
          showTime={display.showTime}
          showDates={display.showDates}
        />
      }
      muted={false}
    />
  );
});

function GroupLine({
  row,
  display,
  selected,
  hovered,
  onHover,
  onClick,
  onExpand,
}: {
  row: Extract<LogViewerRow, { kind: 'group' }>;
  display: LogViewerDisplay;
  selected: boolean;
  hovered: boolean;
  onHover: (id: string | null) => void;
  onClick: (event: React.MouseEvent) => void;
  onExpand: () => void;
}) {
  return (
    <LineRow
      id={row.id}
      line={row.line}
      query={display.query}
      selected={selected}
      hovered={hovered}
      onHover={onHover}
      onClick={onClick}
      time={
        <TimeColumn
          timestamp={row.members[0].timestamp}
          showTime={display.showTime}
          showDates={display.showDates}
        />
      }
      muted
      after={
        <button
          type="button"
          className="log_duplicates"
          onClick={(event) => {
            event.stopPropagation();
            onExpand();
          }}
          title={`Show all ${row.members.length} lines`}
          data-cy="log-viewer-expand-group"
        >
          ×{row.members.length}
        </button>
      }
      testId="log-viewer-group"
    />
  );
}

export function LogViewer({
  rows,
  display,
  selectedIds,
  onClick,
  onExpandGroup,
  newLines,
  onJumpToLatest,
  onPinnedChange,
  emptyMessage,
}: Props) {
  const ref = useRef<HTMLDivElement>(null);
  const pinnedRef = useRef(true);
  const previousRef = useRef<{ firstId?: string; scrollHeight: number }>({
    scrollHeight: 0,
  });
  const [hovered, setHovered] = useState<string | null>(null);

  const firstId = rows[0]?.id;

  useLayoutEffect(() => {
    const element = ref.current;
    if (!element) {
      return;
    }

    const previous = previousRef.current;
    if (pinnedRef.current) {
      element.scrollTop = element.scrollHeight;
    } else if (previous.firstId && previous.firstId !== firstId) {
      // lines were prepended: keep the line the user is reading in place
      element.scrollTop += element.scrollHeight - previous.scrollHeight;
    }
    previousRef.current = { firstId, scrollHeight: element.scrollHeight };
  }, [rows, firstId]);

  function handleScroll(element: HTMLDivElement) {
    previousRef.current = { firstId, scrollHeight: element.scrollHeight };
    const pinned =
      element.scrollHeight - element.scrollTop - element.clientHeight < 40;
    if (pinned !== pinnedRef.current) {
      pinnedRef.current = pinned;
      onPinnedChange(pinned);
    }
  }

  function jumpToLatest() {
    const element = ref.current;
    if (element) {
      element.scrollTop = element.scrollHeight;
    }
    onJumpToLatest();
  }

  return (
    <div className="log_viewer_wrapper">
      <div
        ref={ref}
        className={clsx('log_viewer', display.wrapLines && 'wrap_lines')}
        onScroll={(event) => handleScroll(event.currentTarget)}
        onMouseLeave={() => setHovered(null)}
        data-cy="log-viewer"
      >
        {rows.map((row) =>
          row.kind === 'group' ? (
            <GroupLine
              key={row.id}
              row={row}
              display={display}
              selected={row.members.some((member) =>
                selectedIds.has(member.id)
              )}
              hovered={hovered === row.id}
              onHover={setHovered}
              onClick={(event) => onClick(event, row)}
              onExpand={() => onExpandGroup(row.id)}
            />
          ) : (
            <LogViewerLine
              key={row.id}
              line={row.line}
              display={display}
              selected={selectedIds.has(row.line.id)}
              hovered={hovered === row.line.id}
              onHover={setHovered}
              onClick={(event) => onClick(event, row)}
            />
          )
        )}
        {rows.length === 0 && (
          <div className="line">
            <p className="inner_line">{emptyMessage}</p>
          </div>
        )}
      </div>
      {newLines > 0 && (
        <button
          type="button"
          className="log_viewer_new_lines"
          onClick={jumpToLatest}
          data-cy="logs-jump-to-latest"
        >
          {newLines} new lines
          <ArrowDown className="h-3.5 w-3.5" aria-hidden="true" />
          Jump to latest
        </button>
      )}
    </div>
  );
}
