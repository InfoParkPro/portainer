import {
  AlertTriangle,
  Loader2,
  Maximize2,
  Minimize2,
  RefreshCw,
  Search,
  X,
} from 'lucide-react';

import { Badge } from '@@/Badge';
import { Button } from '@@/buttons';
import { Input } from '@@/form-components/Input';
import { Select } from '@@/form-components/Input/Select';

import { LOG_REFRESH_RATES } from './useDockerLogs';
import { LogViewerMenu } from './LogViewerMenu';
import { LogViewerSettings } from './useLogViewerSettings';

export const LOG_LINE_COUNTS = [100, 500, 1000, 3000, 5000, 10000];

/** minutes before now; 0 fetches everything */
export const FETCH_PRESETS = [
  { value: 0, label: 'All logs' },
  { value: 10, label: 'Last 10 minutes' },
  { value: 60, label: 'Last hour' },
  { value: 240, label: 'Last 4 hours' },
  { value: 1440, label: 'Last day' },
];

type ViewSettings = Pick<
  LogViewerSettings,
  'showTime' | 'showDates' | 'wrapLines' | 'collapseDuplicates'
>;

export type ToolbarProps = {
  search: string;
  onSearch: (search: string) => void;
  searchRef: React.Ref<HTMLInputElement>;
  errorsOnly: boolean;
  onErrorsOnly: (enabled: boolean) => void;
  matchCount: number;
  filtered: boolean;
  lineCount: number;
  onLineCount: (count: number) => void;
  sinceMinutes: number;
  onSince: (minutes: number) => void;
  view: ViewSettings;
  onView: (patch: Partial<ViewSettings>) => void;
  onRefresh: () => void;
  loading: boolean;
  fullscreen: boolean;
  onToggleFullscreen: () => void;
};

export function LogViewerToolbar({
  search,
  onSearch,
  searchRef,
  errorsOnly,
  onErrorsOnly,
  matchCount,
  filtered,
  lineCount,
  onLineCount,
  sinceMinutes,
  onSince,
  view,
  onView,
  onRefresh,
  loading,
  fullscreen,
  onToggleFullscreen,
}: ToolbarProps) {
  return (
    <div className="log-viewer-toolbar" data-cy="logs-toolbar">
      <div className="input-group log-viewer-search">
        <span className="input-group-addon">
          <Search className="h-4 w-4" aria-hidden="true" />
        </span>
        <Input
          mRef={searchRef}
          type="text"
          value={search}
          onChange={(e) => onSearch(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Escape') {
              onSearch('');
              e.currentTarget.blur();
            }
          }}
          placeholder="Filter log messages..."
          aria-label="Filter log messages"
          data-cy="logs-search"
        />
        {search ? (
          <span className="input-group-btn">
            <Button
              onClick={() => onSearch('')}
              icon={X}
              title="Clear filter (Esc)"
              data-cy="logs-search-clear"
            />
          </span>
        ) : (
          <span
            className="input-group-addon log-viewer-shortcut"
            title="Press / to search"
          >
            /
          </span>
        )}
      </div>

      <Button
        color={errorsOnly ? 'primary' : 'default'}
        onClick={() => onErrorsOnly(!errorsOnly)}
        icon={AlertTriangle}
        data-cy="logs-errors-only"
      >
        Errors only
      </Button>
      {filtered && (
        <span className="flex items-center">
          <Badge type="info" data-cy="logs-match-count">
            {matchCount} matches
          </Badge>
        </span>
      )}

      <Select
        aria-label="Number of lines"
        value={lineCount}
        onChange={(e) => onLineCount(Number(e.target.value))}
        options={LOG_LINE_COUNTS.map((count) => ({
          value: count,
          label: `${count} lines`,
        }))}
        className="log-viewer-select"
        data-cy="logs-line-count"
      />
      <Select
        aria-label="Fetch logs since"
        value={sinceMinutes}
        onChange={(e) => onSince(Number(e.target.value))}
        options={FETCH_PRESETS}
        className="log-viewer-select"
        data-cy="logs-since"
      />

      <LogViewerMenu
        label="View"
        icon={<span className="icon fa fa-sliders" aria-hidden="true" />}
        data-cy="logs-view-menu"
        entries={[
          {
            label: 'Show time',
            checked: view.showTime,
            onSelect: () => onView({ showTime: !view.showTime }),
          },
          {
            label: 'Show dates',
            checked: view.showDates,
            onSelect: () => onView({ showDates: !view.showDates }),
            disabled: !view.showTime,
          },
          {
            label: 'Wrap lines',
            checked: view.wrapLines,
            onSelect: () => onView({ wrapLines: !view.wrapLines }),
          },
          {
            label: 'Collapse duplicates',
            checked: view.collapseDuplicates,
            onSelect: () =>
              onView({ collapseDuplicates: !view.collapseDuplicates }),
          },
        ]}
      />

      <Button
        onClick={onRefresh}
        icon={RefreshCw}
        title="Reload the log window"
        data-cy="logs-refresh"
      >
        Refresh
      </Button>
      {loading && (
        <Loader2 className="h-4 w-4 animate-spin" aria-label="Loading" />
      )}
      <Button
        onClick={onToggleFullscreen}
        icon={fullscreen ? Minimize2 : Maximize2}
        color="default"
        title={fullscreen ? 'Exit fullscreen (Esc)' : 'Fullscreen'}
        data-cy="logs-fullscreen"
      />
    </div>
  );
}

export type StatusProps = {
  hasEarlier: boolean;
  loadingEarlier: boolean;
  onLoadEarlier: () => void;
  loadedCount: number;
  selection: {
    count: number;
    onCopy: () => void;
    onClear: () => void;
    copied: boolean;
  };
  lastUpdated: Date | null;
  autoRefresh: boolean;
  onAutoRefresh: (enabled: boolean) => void;
  refreshRate: number;
  onRefreshRate: (rate: number) => void;
};

export function LogViewerStatus({
  hasEarlier,
  loadingEarlier,
  onLoadEarlier,
  loadedCount,
  selection,
  lastUpdated,
  autoRefresh,
  onAutoRefresh,
  refreshRate,
  onRefreshRate,
}: StatusProps) {
  return (
    <div className="log-viewer-status" data-cy="logs-status-bar">
      <div className="flex items-center gap-3">
        {hasEarlier && (
          <Button
            onClick={onLoadEarlier}
            disabled={loadingEarlier}
            color="link"
            className="!ml-0 !px-0"
            data-cy="logs-load-earlier"
          >
            ↑ Load earlier lines
          </Button>
        )}
        <span className="text-muted" data-cy="logs-loaded-count">
          {loadedCount} lines loaded
        </span>
      </div>

      {selection.count > 0 ? (
        <div className="log-viewer-selection" data-cy="logs-selection">
          <strong>{selection.count} lines selected</strong>
          <Button
            onClick={selection.onCopy}
            color="link"
            className="!px-1"
            data-cy="logs-copy-selection"
          >
            {selection.copied ? 'Copied' : 'Copy selected'}
          </Button>
          <Button
            onClick={selection.onClear}
            color="link"
            className="!px-1"
            data-cy="logs-unselect"
          >
            Clear
          </Button>
        </div>
      ) : (
        <span className="text-muted" data-cy="logs-status">
          {lastUpdated ? `Updated ${formatClock(lastUpdated)}` : ''}
        </span>
      )}

      <div className="flex items-center gap-1">
        <Button
          onClick={() => onAutoRefresh(!autoRefresh)}
          color="default"
          className="!ml-0"
          title={autoRefresh ? 'Pause auto-refresh' : 'Resume auto-refresh'}
          data-cy="logs-auto-refresh"
        >
          <span
            className={
              autoRefresh ? 'log-live-dot log-live-dot-on' : 'log-live-dot'
            }
            aria-hidden="true"
          />
          Auto-refresh
        </Button>
        {autoRefresh && (
          <LogViewerMenu
            label={`${refreshRate}s`}
            data-cy="logs-refresh-rate"
            entries={LOG_REFRESH_RATES.map((rate) => ({
              label: `every ${rate}s`,
              checked: rate === refreshRate,
              onSelect: () => onRefreshRate(rate),
            }))}
          />
        )}
      </div>
    </div>
  );
}

function formatClock(date: Date) {
  return [date.getHours(), date.getMinutes(), date.getSeconds()]
    .map((part) => String(part).padStart(2, '0'))
    .join(':');
}
