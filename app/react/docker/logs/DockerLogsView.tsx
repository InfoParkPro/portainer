import clsx from 'clsx';
import {
  AlertTriangle,
  ArrowUp,
  Download,
  Loader2,
  RefreshCw,
  Search,
  X,
} from 'lucide-react';
import moment from 'moment';
import { ComponentProps, ReactNode, useMemo, useState } from 'react';
import { saveAs } from 'file-saver';

import { useCopy } from '@/react/components/buttons/CopyButton/useCopy';

import { Badge } from '@@/Badge';
import { Button } from '@@/buttons';
import { InformationPanel } from '@@/InformationPanel';
import { Input } from '@@/form-components/Input';
import { Select } from '@@/form-components/Input/Select';
import { SwitchField } from '@@/form-components/SwitchField';
import { TextTip } from '@@/Tip/TextTip';
import { PageHeader } from '@@/PageHeader';
import { Widget, WidgetBody, WidgetTitle } from '@@/Widget';

import { LogViewer } from './LogViewer';
import {
  DEFAULT_LOG_LINE_COUNT,
  LOG_REFRESH_RATES,
  useDockerLogs,
} from './useDockerLogs';
import { LogLine } from './types';

/** minutes before now; 0 fetches everything */
const FETCH_PRESETS = [
  { value: 0, label: 'All logs' },
  { value: 10, label: 'Last 10 minutes' },
  { value: 60, label: 'Last hour' },
  { value: 240, label: 'Last 4 hours' },
  { value: 1440, label: 'Last day' },
];

const LINE_COUNTS = [100, 500, 1000, 3000, 5000, 10000];

const ERROR_PATTERN = /error|exception|fatal|panic|traceback|critical/i;

export type DockerLogsViewProps = {
  title: string;
  breadcrumbs: ComponentProps<typeof PageHeader>['breadcrumbs'];
  /** used for download file names */
  resourceName: string;
  /** Docker proxy URL of the logs */
  url: string;
  /** the container logs raw text instead of the multiplexed stream */
  tty: boolean;
  /** false when the logging driver is disabled */
  enabled: boolean;
  /** header for agent environments */
  nodeName?: string;
  /** plain text export of the complete log, when the server offers one */
  fullLogUrl?: (options: { timestamps: boolean; since: string }) => string;
  /** shown instead of the viewer when logging is disabled */
  disabledMessage?: ReactNode;
};

export function DockerLogsView({
  title,
  breadcrumbs,
  resourceName,
  url,
  tty,
  enabled,
  nodeName,
  fullLogUrl,
  disabledMessage = 'Logging is disabled for this container.',
}: DockerLogsViewProps) {
  const [lineCount, setLineCount] = useState(DEFAULT_LOG_LINE_COUNT);
  const [sinceMinutes, setSinceMinutes] = useState(0);
  const [autoRefresh, setAutoRefresh] = useState(true);
  const [refreshRate, setRefreshRate] = useState<number>(3);
  const [displayTimestamps, setDisplayTimestamps] = useState(false);
  const [wrapLines, setWrapLines] = useState(true);
  const [search, setSearch] = useState('');
  const [errorsOnly, setErrorsOnly] = useState(false);
  const [selectedIds, setSelectedIds] = useState<Set<string>>(new Set());

  // the preset is resolved when it changes, not on every render
  const sinceDate = useMemo(
    () =>
      sinceMinutes ? moment().subtract(sinceMinutes, 'minutes').format() : '',
    [sinceMinutes]
  );

  const {
    lines,
    loading,
    error,
    hasEarlier,
    loadingEarlier,
    lastUpdated,
    refresh,
    loadEarlier,
  } = useDockerLogs({
    url,
    tty,
    nodeName,
    enabled,
    lineCount,
    since: sinceDate,
    autoRefresh,
    refreshRate,
  });

  const query = search.trim().toLowerCase();
  const visibleLines = useMemo(
    () =>
      lines.filter(
        (line) =>
          (!errorsOnly || ERROR_PATTERN.test(line.text)) &&
          (!query || line.text.toLowerCase().includes(query))
      ),
    [lines, errorsOnly, query]
  );

  const filtered = errorsOnly || query !== '';
  const emptyMessage = !enabled
    ? ''
    : loading
      ? 'Loading logs...'
      : filtered
        ? `No log line matching the filter`
        : 'No logs available';

  const { handleCopy, copiedSuccessfully } = useCopy(() =>
    visibleLines.map((line) => lineText(line, displayTimestamps)).join('\n')
  );
  const {
    handleCopy: handleCopySelection,
    copiedSuccessfully: selectionCopied,
  } = useCopy(() =>
    visibleLines
      .filter((line) => selectedIds.has(line.id))
      .map((line) => lineText(line, displayTimestamps))
      .join('\n')
  );

  function toggleSelect(id: string) {
    setSelectedIds((current) => {
      const next = new Set(current);
      if (next.has(id)) {
        next.delete(id);
      } else {
        next.add(id);
      }
      return next;
    });
  }

  function downloadVisible() {
    const text = visibleLines
      .map((line) => lineText(line, displayTimestamps))
      .join('\n');
    saveAs(new Blob([text]), `${resourceName}_logs.txt`);
  }

  const lastUpdatedText = lastUpdated
    ? moment(lastUpdated).format('HH:mm:ss')
    : null;

  return (
    <>
      <PageHeader title={title} breadcrumbs={breadcrumbs} />

      {!enabled && (
        <div className="row">
          <div className="col-sm-12">
            <InformationPanel>
              <TextTip color="blue">{disabledMessage}</TextTip>
            </InformationPanel>
          </div>
        </div>
      )}

      {enabled && (
        <>
          <div className="row">
            <div className="col-sm-12">
              <Widget>
                <WidgetTitle title="Log viewer settings" icon="file" />
                <WidgetBody>
                  <form className="form-horizontal">
                    <div className="form-group">
                      <label
                        className="col-sm-2 control-label text-left"
                        htmlFor="logs_line_count"
                      >
                        Lines
                      </label>
                      <div className="col-sm-3">
                        <Select
                          id="logs_line_count"
                          value={lineCount}
                          onChange={(e) => setLineCount(Number(e.target.value))}
                          options={LINE_COUNTS.map((count) => ({
                            value: count,
                            label: `${count} lines`,
                          }))}
                          data-cy="logs-line-count"
                        />
                      </div>
                      <label
                        className="col-sm-1 control-label text-left"
                        htmlFor="logs_since"
                      >
                        Fetch
                      </label>
                      <div className="col-sm-3">
                        <Select
                          id="logs_since"
                          value={sinceMinutes}
                          onChange={(e) =>
                            setSinceMinutes(Number(e.target.value))
                          }
                          options={FETCH_PRESETS}
                          data-cy="logs-since"
                        />
                      </div>
                    </div>
                    <div className="form-group">
                      <label
                        className="col-sm-2 control-label text-left"
                        htmlFor="logs_search"
                      >
                        Search
                      </label>
                      <div className="col-sm-5">
                        <div className="input-group">
                          <span className="input-group-addon">
                            <Search className="lucide" size="16" />
                          </span>
                          <Input
                            id="logs_search"
                            type="text"
                            value={search}
                            onChange={(e) => setSearch(e.target.value)}
                            placeholder="Filter..."
                            data-cy="logs-search"
                          />
                          {search && (
                            <span className="input-group-btn">
                              <Button
                                onClick={() => setSearch('')}
                                icon={X}
                                data-cy="logs-search-clear"
                              />
                            </span>
                          )}
                        </div>
                      </div>
                      <div className="col-sm-5">
                        <Button
                          color={errorsOnly ? 'primary' : 'default'}
                          onClick={() => setErrorsOnly(!errorsOnly)}
                          icon={AlertTriangle}
                          data-cy="logs-errors-only"
                        >
                          Errors only
                        </Button>
                        {filtered && (
                          <span className="space-left vertical-center">
                            <Badge type="info">
                              {visibleLines.length} matches
                            </Badge>
                          </span>
                        )}
                      </div>
                    </div>
                    <div className="form-group">
                      <div className="col-sm-3">
                        <SwitchField
                          label="Auto-refresh"
                          checked={autoRefresh}
                          onChange={setAutoRefresh}
                          data-cy="logs-auto-refresh"
                        />
                      </div>
                      {autoRefresh && (
                        <div className="col-sm-2">
                          <Select
                            value={refreshRate}
                            onChange={(e) =>
                              setRefreshRate(Number(e.target.value))
                            }
                            options={LOG_REFRESH_RATES.map((rate) => ({
                              value: rate,
                              label: `every ${rate}s`,
                            }))}
                            aria-label="Refresh rate"
                            data-cy="logs-refresh-rate"
                          />
                        </div>
                      )}
                      <div className="col-sm-2">
                        <Button
                          onClick={refresh}
                          icon={RefreshCw}
                          data-cy="logs-refresh"
                        >
                          Refresh
                        </Button>
                        {loading && (
                          <Loader2
                            className="lucide space-left vertical-center"
                            size="16"
                          />
                        )}
                      </div>
                      <div className="col-sm-2">
                        <span
                          className="vertical-center text-muted"
                          data-cy="logs-status"
                        >
                          {lastUpdatedText ? `updated ${lastUpdatedText}` : ''}
                        </span>
                      </div>
                      <div className="col-sm-3">
                        <span className="text-muted vertical-center space-right">
                          {lines.length} lines
                        </span>
                        {hasEarlier && (
                          <Button
                            onClick={loadEarlier}
                            icon={ArrowUp}
                            disabled={loadingEarlier}
                            data-cy="logs-load-earlier"
                          >
                            Load earlier lines
                          </Button>
                        )}
                      </div>
                    </div>
                    <div className="form-group">
                      <div className="col-sm-2">
                        <SwitchField
                          label="Wrap lines"
                          checked={wrapLines}
                          onChange={setWrapLines}
                          data-cy="logs-wrap-lines"
                        />
                      </div>
                      <div className="col-sm-3">
                        <SwitchField
                          label="Display timestamps"
                          checked={displayTimestamps}
                          onChange={setDisplayTimestamps}
                          data-cy="logs-display-timestamps"
                        />
                      </div>
                      <div className="col-sm-7">
                        <Button
                          onClick={handleCopy}
                          disabled={!visibleLines.length}
                          data-cy="logs-copy"
                        >
                          {copiedSuccessfully ? 'Copied' : 'Copy'}
                        </Button>
                        <Button
                          onClick={handleCopySelection}
                          disabled={!selectedIds.size}
                          data-cy="logs-copy-selection"
                        >
                          {selectionCopied ? 'Copied' : 'Copy selected lines'}
                        </Button>
                        <Button
                          onClick={() => setSelectedIds(new Set())}
                          disabled={!selectedIds.size}
                          data-cy="logs-unselect"
                        >
                          Unselect
                        </Button>
                        <Button
                          onClick={downloadVisible}
                          disabled={!visibleLines.length}
                          icon={Download}
                          data-cy="logs-download-visible"
                        >
                          Download visible
                        </Button>
                        {fullLogUrl && (
                          <Button
                            as="a"
                            icon={Download}
                            props={{
                              href: fullLogUrl({
                                timestamps: displayTimestamps,
                                since: sinceDate,
                              }),
                              download: `${resourceName}_full.log`,
                            }}
                            data-cy="logs-download-full"
                          >
                            Download full log
                          </Button>
                        )}
                      </div>
                    </div>
                  </form>
                </WidgetBody>
              </Widget>
            </div>
          </div>

          {error && (
            <div className="row">
              <div className="col-sm-12">
                <InformationPanel>
                  <TextTip color="red">
                    Unable to retrieve logs: {error}
                    <Button
                      color="link"
                      onClick={refresh}
                      className={clsx('!ml-2')}
                      data-cy="logs-retry"
                    >
                      Retry
                    </Button>
                  </TextTip>
                </InformationPanel>
              </div>
            </div>
          )}

          <div className="row" style={{ height: '54vh' }}>
            <div className="col-sm-12" style={{ height: '100%' }}>
              <LogViewer
                lines={visibleLines}
                displayTimestamps={displayTimestamps}
                wrapLines={wrapLines}
                autoScroll={autoRefresh}
                selectedIds={selectedIds}
                onToggleSelect={toggleSelect}
                emptyMessage={emptyMessage}
              />
            </div>
          </div>
        </>
      )}
    </>
  );
}

function lineText(line: LogLine, displayTimestamps: boolean) {
  return displayTimestamps || !line.timestamp
    ? line.text
    : line.text.slice(line.timestamp.length + 1);
}
