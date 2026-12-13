import clsx from 'clsx';
import { Download, Copy } from 'lucide-react';
import moment from 'moment';
import {
  ComponentProps,
  ReactNode,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { saveAs } from 'file-saver';

import { useCopy } from '@/react/components/buttons/CopyButton/useCopy';

import { Button } from '@@/buttons';
import { InformationPanel } from '@@/InformationPanel';
import { TextTip } from '@@/Tip/TextTip';
import { PageHeader } from '@@/PageHeader';
import { Widget, WidgetBody } from '@@/Widget';

import { groupDuplicates, LogViewerRow } from './groupDuplicates';
import { LogViewer, LogViewerDisplay } from './LogViewer';
import { LogViewerMenu } from './LogViewerMenu';
import { LogViewerStatus, LogViewerToolbar } from './LogViewerControls';
import { LogLine } from './types';
import { useDockerLogs } from './useDockerLogs';
import { useLogViewerSettings } from './useLogViewerSettings';

const ERROR_PATTERN = /error|exception|fatal|panic|traceback|critical/i;

export type DockerLogsViewProps = {
  title: string;
  breadcrumbs: ComponentProps<typeof PageHeader>['breadcrumbs'];
  /** used for download file names */
  resourceName: string;
  /** Docker proxy URL of the logs, without the /api prefix */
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
  const [settings, updateSettings] = useLogViewerSettings();
  const {
    lineCount,
    sinceMinutes,
    autoRefresh,
    refreshRate,
    showTime,
    showDates,
    wrapLines,
    collapseDuplicates,
  } = settings;

  const [search, setSearch] = useState('');
  const [errorsOnly, setErrorsOnly] = useState(false);
  const [selectedIds, setSelectedIds] = useState<Set<string>>(new Set());
  const [expandedGroups, setExpandedGroups] = useState<Set<string>>(new Set());
  const [pinned, setPinned] = useState(true);
  const [fullscreen, setFullscreen] = useState(false);
  const searchRef = useRef<HTMLInputElement>(null);
  const widgetRef = useRef<HTMLDivElement>(null);
  const anchorRef = useRef<string | null>(null);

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
    appendedTotal,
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

  const query = search.trim();
  const lowerQuery = query.toLowerCase();
  const visibleLines = useMemo(
    () =>
      lines.filter(
        (line) =>
          (!errorsOnly || ERROR_PATTERN.test(line.text)) &&
          (!query || line.text.toLowerCase().includes(lowerQuery))
      ),
    [lines, errorsOnly, query, lowerQuery]
  );

  const rows = useMemo<LogViewerRow[]>(() => {
    if (!collapseDuplicates) {
      return visibleLines.map((line) => ({ kind: 'line', id: line.id, line }));
    }
    return groupDuplicates(visibleLines).flatMap((row) =>
      row.kind === 'group' && expandedGroups.has(row.id)
        ? row.members.map((line) => ({
            kind: 'line' as const,
            id: line.id,
            line,
          }))
        : [row]
    );
  }, [visibleLines, collapseDuplicates, expandedGroups]);

  // every visible line in display order, including the members of collapsed groups
  const flatIds = useMemo(
    () =>
      rows.flatMap((row) =>
        row.kind === 'group'
          ? row.members.map((member) => member.id)
          : [row.line.id]
      ),
    [rows]
  );

  // lines that arrived while the user reads higher up are offered as a pill
  const [seenAppended, setSeenAppended] = useState(0);
  const newLines = pinned ? 0 : Math.max(0, appendedTotal - seenAppended);

  // "/" focuses the filter, unless the user is typing somewhere else
  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if (event.key !== '/' || event.ctrlKey || event.metaKey || event.altKey) {
        return;
      }
      const target = event.target as HTMLElement | null;
      if (target && ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName)) {
        return;
      }
      event.preventDefault();
      searchRef.current?.focus();
    }
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  }, []);

  // Esc leaves the browser fullscreen by itself; the in-page maximized mode
  // needs its own listener
  useEffect(() => {
    function onFullscreenChange() {
      setFullscreen(document.fullscreenElement === widgetRef.current);
    }
    function onEscape(event: KeyboardEvent) {
      if (event.key === 'Escape' && !document.fullscreenElement) {
        setFullscreen(false);
      }
    }
    document.addEventListener('fullscreenchange', onFullscreenChange);
    document.addEventListener('keydown', onEscape);
    return () => {
      document.removeEventListener('fullscreenchange', onFullscreenChange);
      document.removeEventListener('keydown', onEscape);
    };
  }, []);

  async function toggleFullscreen() {
    const element = widgetRef.current;
    if (!element) {
      return;
    }
    if (document.fullscreenElement) {
      document.exitFullscreen().catch(() => undefined);
      return;
    }
    try {
      await element.requestFullscreen();
    } catch {
      // no Fullscreen API or denied: maximize inside the page instead
      setFullscreen(true);
    }
  }

  function exitFullscreen() {
    if (document.fullscreenElement) {
      document.exitFullscreen().catch(() => undefined);
    }
    setFullscreen(false);
  }

  function handleClick(event: React.MouseEvent, row: LogViewerRow) {
    const ids =
      row.kind === 'group'
        ? row.members.map((member) => member.id)
        : [row.line.id];
    const target = ids[0];
    const anchor = anchorRef.current;

    if (event.shiftKey && anchor) {
      const from = flatIds.indexOf(anchor);
      const to = flatIds.indexOf(target);
      if (from !== -1 && to !== -1) {
        const [start, end] = from < to ? [from, to] : [to, from];
        setSelectedIds(new Set(flatIds.slice(start, end + 1)));
        return;
      }
    }

    if (event.ctrlKey || event.metaKey) {
      setSelectedIds((current) => {
        const next = new Set(current);
        const allSelected = ids.every((id) => next.has(id));
        ids.forEach((id) => (allSelected ? next.delete(id) : next.add(id)));
        return next;
      });
    } else {
      setSelectedIds(new Set(ids));
    }
    anchorRef.current = target;
  }

  const visibleText = useCallback(
    () => visibleLines.map((line) => lineText(line, showTime)).join('\n'),
    [visibleLines, showTime]
  );
  const selectedText = useCallback(
    () =>
      visibleLines
        .filter((line) => selectedIds.has(line.id))
        .map((line) => lineText(line, showTime))
        .join('\n'),
    [visibleLines, selectedIds, showTime]
  );
  const { handleCopy: copyVisible, copiedSuccessfully: visibleCopied } =
    useCopy(visibleText);
  const { handleCopy: copySelected, copiedSuccessfully: selectedCopied } =
    useCopy(selectedText);

  function downloadVisible() {
    saveAs(new Blob([visibleText()]), `${resourceName}_logs.txt`);
  }

  function downloadFull() {
    const link = document.createElement('a');
    link.href = fullLogUrl?.({ timestamps: showTime, since: sinceDate }) ?? '';
    link.download = `${resourceName}_full.log`;
    document.body.appendChild(link);
    link.click();
    link.remove();
  }

  const display: LogViewerDisplay = { showTime, showDates, wrapLines, query };
  const filtered = errorsOnly || query !== '';
  const emptyMessage = !enabled
    ? ''
    : loading
      ? 'Loading logs...'
      : filtered
        ? 'No log line matching the filter'
        : 'No logs available';

  return (
    <>
      <PageHeader title={title} breadcrumbs={breadcrumbs}>
        <Button
          onClick={copyVisible}
          disabled={!visibleLines.length}
          icon={Copy}
          color="default"
          data-cy="logs-copy"
        >
          {visibleCopied ? 'Copied' : 'Copy visible'}
        </Button>
        <LogViewerMenu
          label="Export"
          align="right"
          icon={<Download className="h-4 w-4" aria-hidden="true" />}
          data-cy="logs-export-menu"
          entries={[
            {
              label: 'Download visible lines',
              onSelect: downloadVisible,
              disabled: !visibleLines.length,
            },
            {
              label: 'Download full log',
              onSelect: downloadFull,
              disabled: !fullLogUrl,
            },
          ]}
        />
      </PageHeader>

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
        <div className="row">
          <div className="col-sm-12">
            <div
              ref={widgetRef}
              className={clsx(
                'log-viewer_widget',
                fullscreen && 'log-viewer_widget_fullscreen'
              )}
              data-cy="logs-widget"
            >
              <Widget className="!mb-0">
                <WidgetBody className="log-viewer_body">
                  <LogViewerToolbar
                    search={search}
                    onSearch={setSearch}
                    searchRef={searchRef}
                    errorsOnly={errorsOnly}
                    onErrorsOnly={setErrorsOnly}
                    matchCount={visibleLines.length}
                    filtered={filtered}
                    lineCount={lineCount}
                    onLineCount={(count) =>
                      updateSettings({ lineCount: count })
                    }
                    sinceMinutes={sinceMinutes}
                    onSince={(minutes) =>
                      updateSettings({ sinceMinutes: minutes })
                    }
                    view={{
                      showTime,
                      showDates,
                      wrapLines,
                      collapseDuplicates,
                    }}
                    onView={(patch) => updateSettings(patch)}
                    onRefresh={refresh}
                    loading={loading}
                    fullscreen={fullscreen}
                    onToggleFullscreen={
                      fullscreen ? exitFullscreen : toggleFullscreen
                    }
                  />

                  <LogViewerStatus
                    hasEarlier={hasEarlier}
                    loadingEarlier={loadingEarlier}
                    onLoadEarlier={loadEarlier}
                    loadedCount={visibleLines.length}
                    selection={{
                      count: visibleLines.filter((line) =>
                        selectedIds.has(line.id)
                      ).length,
                      onCopy: copySelected,
                      onClear: () => setSelectedIds(new Set()),
                      copied: selectedCopied,
                    }}
                    lastUpdated={lastUpdated}
                    autoRefresh={autoRefresh}
                    onAutoRefresh={(value) =>
                      updateSettings({ autoRefresh: value })
                    }
                    refreshRate={refreshRate}
                    onRefreshRate={(rate) =>
                      updateSettings({ refreshRate: rate })
                    }
                  />

                  {error && (
                    <div className="log-viewer-error">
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
                    </div>
                  )}

                  <div className="log-viewer-area">
                    <LogViewer
                      rows={rows}
                      display={display}
                      selectedIds={selectedIds}
                      onClick={handleClick}
                      onExpandGroup={(groupId) =>
                        setExpandedGroups((current) =>
                          new Set(current).add(groupId)
                        )
                      }
                      newLines={newLines}
                      onJumpToLatest={() => setSeenAppended(appendedTotal)}
                      onPinnedChange={(value) => {
                        setPinned(value);
                        if (value) {
                          setSeenAppended(appendedTotal);
                        }
                      }}
                      emptyMessage={emptyMessage}
                    />
                  </div>
                </WidgetBody>
              </Widget>
            </div>
          </div>
        </div>
      )}
    </>
  );
}

function lineText(line: LogLine, withTimestamp: boolean) {
  return withTimestamp || !line.timestamp
    ? line.text
    : line.text.slice(line.timestamp.length + 1);
}
