import { useCallback, useEffect, useRef, useState } from 'react';

import { fetchDockerLogs } from './fetchDockerLogs';
import { appendLines, prependLines } from './mergeLogLines';
import {
  compareTimestamps,
  fromUnixNanos,
  toUnixNanos,
} from './parseDockerLogs';
import { LogLine } from './types';

export const DEFAULT_LOG_LINE_COUNT = 100;
export const LOG_REFRESH_RATES = [3, 5, 10, 30, 60] as const;

export type DockerLogsSettings = {
  /** Docker proxy URL of the container, service or task logs */
  url: string;
  /** the container logs raw text instead of the multiplexed stream */
  tty: boolean;
  /** false when the logging driver is disabled: nothing is fetched */
  enabled: boolean;
  /** node of an agent environment */
  nodeName?: string;
  /** number of lines of the window */
  lineCount: number;
  /** ISO date of the "Fetch" preset, empty for all logs */
  since: string;
  autoRefresh: boolean;
  /** seconds between two updates */
  refreshRate: number;
};

export type DockerLogsState = {
  lines: LogLine[];
  /** a full load is in flight */
  loading: boolean;
  error: string | null;
  /** the first window was full, so older lines probably exist */
  hasEarlier: boolean;
  loadingEarlier: boolean;
  lastUpdated: Date | null;
  /** number of lines appended by updates since the window was loaded */
  appendedTotal: number;
  /** reloads the window from scratch */
  refresh: () => void;
  /** loads the lines before the first loaded one */
  loadEarlier: () => void;
};

function errorMessage(e: unknown) {
  return e instanceof Error ? e.message : String(e);
}

/**
 * Loads a window of Docker logs and keeps it up to date. Every update only
 * asks Docker for the lines newer than the last loaded one, and the next
 * update is scheduled after the previous one completed, so a slow request
 * never stacks on another one. Polling pauses while the tab is hidden.
 */
export function useDockerLogs(settings: DockerLogsSettings): DockerLogsState {
  const [lines, setLines] = useState<LogLine[]>([]);
  const [loading, setLoading] = useState(settings.enabled);
  const [error, setError] = useState<string | null>(null);
  const [hasEarlier, setHasEarlier] = useState(false);
  const [loadingEarlier, setLoadingEarlier] = useState(false);
  const [lastUpdated, setLastUpdated] = useState<Date | null>(null);
  const [appendedTotal, setAppendedTotal] = useState(0);

  // the callbacks read the latest values through refs that are synced after
  // every render, so a request that completes late uses current settings
  const settingsRef = useRef(settings);
  const linesRef = useRef(lines);
  useEffect(() => {
    settingsRef.current = settings;
    linesRef.current = lines;
  });

  const extraCountRef = useRef(0);
  const nextIdRef = useRef(0);
  const requestIdRef = useRef(0);
  const inFlightRef = useRef(false);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const isCurrent = useCallback(
    (requestId: number) =>
      mountedRef.current && requestId === requestIdRef.current,
    []
  );

  const loadFull = useCallback(async () => {
    const { url, tty, nodeName, lineCount, since, enabled } =
      settingsRef.current;
    if (!enabled) {
      return;
    }

    const requestId = ++requestIdRef.current;
    inFlightRef.current = true;
    extraCountRef.current = 0;
    setLoading(true);
    setHasEarlier(false);

    try {
      const incoming = await fetchDockerLogs(url, {
        tty,
        nodeName,
        tail: lineCount,
        since: since ? Math.floor(Date.parse(since) / 1000) : undefined,
      });
      if (!isCurrent(requestId)) {
        return;
      }

      const merged = appendLines([], incoming, 0, lineCount, nextIdRef.current);
      nextIdRef.current = merged.nextId;
      setLines(merged.lines);
      setHasEarlier(incoming.length >= lineCount);
      setError(null);
      setLastUpdated(new Date());
    } catch (e) {
      if (!isCurrent(requestId)) {
        return;
      }
      setError(errorMessage(e));
    } finally {
      if (isCurrent(requestId)) {
        setLoading(false);
        inFlightRef.current = false;
      }
    }
  }, [isCurrent]);

  const poll = useCallback(async () => {
    const { url, tty, nodeName, lineCount } = settingsRef.current;
    if (inFlightRef.current) {
      return;
    }

    const requestId = ++requestIdRef.current;
    inFlightRef.current = true;
    const since = linesRef.current[linesRef.current.length - 1]?.timestamp;

    try {
      const incoming = await fetchDockerLogs(url, {
        tty,
        nodeName,
        tail: lineCount,
        since,
      });
      if (!isCurrent(requestId)) {
        return;
      }

      const merged = appendLines(
        linesRef.current,
        incoming,
        extraCountRef.current,
        lineCount,
        nextIdRef.current
      );
      nextIdRef.current = merged.nextId;
      setLines(merged.lines);
      setAppendedTotal((total) => total + merged.added);
      setError(null);
      setLastUpdated(new Date());
    } catch (e) {
      if (!isCurrent(requestId)) {
        return;
      }
      setError(errorMessage(e));
    } finally {
      if (isCurrent(requestId)) {
        inFlightRef.current = false;
      }
    }
  }, [isCurrent]);

  const loadEarlier = useCallback(async () => {
    const { url, tty, nodeName, lineCount } = settingsRef.current;
    const current = linesRef.current;
    const first = current[0]?.timestamp;
    if (!first || inFlightRef.current) {
      return;
    }

    const requestId = ++requestIdRef.current;
    inFlightRef.current = true;
    setLoadingEarlier(true);

    // Docker pages from the end of the log: tail ignores until, so the lines
    // before the window are fetched by time. The loaded window gives the
    // density of the log; when the period before it was quiet, the range is
    // widened a few times instead of asking for everything.
    const firstNanos = toUnixNanos(first);
    const lastNanos = toUnixNanos(current[current.length - 1]?.timestamp);
    let span = Math.max(lastNanos - firstNanos, 1e9);
    let addedLines: LogLine[] = [];

    try {
      for (let attempt = 0; attempt < 3; attempt += 1) {
        const incoming = await fetchDockerLogs(url, {
          tty,
          nodeName,
          since: fromUnixNanos(firstNanos - span),
          until: fromUnixNanos(firstNanos),
        });
        if (!isCurrent(requestId)) {
          return;
        }

        addedLines = incoming.filter(
          (line) => compareTimestamps(line.timestamp ?? '', first) < 0
        );
        if (addedLines.length >= lineCount / 5) {
          break;
        }
        span *= 4;
      }

      const merged = prependLines(current, addedLines, nextIdRef.current);
      nextIdRef.current = merged.nextId;
      extraCountRef.current += merged.added;
      setLines(merged.lines);
      setHasEarlier(merged.added > 0);
      setError(null);
    } catch (e) {
      if (!isCurrent(requestId)) {
        return;
      }
      setError(errorMessage(e));
    } finally {
      if (isCurrent(requestId)) {
        setLoadingEarlier(false);
        inFlightRef.current = false;
      }
    }
  }, [isCurrent]);

  // a full load whenever the window definition changes
  useEffect(() => {
    loadFull();
  }, [
    settings.url,
    settings.tty,
    settings.nodeName,
    settings.lineCount,
    settings.since,
    settings.enabled,
    loadFull,
  ]);

  // the next update is scheduled after every completed one
  useEffect(() => {
    if (!settings.enabled || !settings.autoRefresh || error || !lastUpdated) {
      return;
    }

    const timer = setTimeout(() => {
      poll();
    }, settings.refreshRate * 1000);

    function onVisibilityChange() {
      if (!document.hidden) {
        clearTimeout(timer);
        poll();
      }
    }
    document.addEventListener('visibilitychange', onVisibilityChange);

    return () => {
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', onVisibilityChange);
    };
  }, [
    settings.enabled,
    settings.autoRefresh,
    settings.refreshRate,
    error,
    lastUpdated,
    poll,
  ]);

  function refresh() {
    loadFull();
  }

  return {
    lines,
    loading,
    error,
    hasEarlier,
    loadingEarlier,
    lastUpdated,
    appendedTotal,
    refresh,
    loadEarlier,
  };
}
