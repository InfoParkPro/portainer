import { useEffect, useState } from 'react';

const STORAGE_KEY = 'portainer.docker.logViewer.settings';

export type LogViewerSettings = {
  lineCount: number;
  /** minutes before now for the Fetch preset; 0 fetches everything */
  sinceMinutes: number;
  autoRefresh: boolean;
  /** seconds between two updates */
  refreshRate: number;
  showTime: boolean;
  showDates: boolean;
  wrapLines: boolean;
  collapseDuplicates: boolean;
};

export const DEFAULT_LOG_VIEWER_SETTINGS: LogViewerSettings = {
  lineCount: 100,
  sinceMinutes: 0,
  autoRefresh: true,
  refreshRate: 3,
  showTime: true,
  showDates: false,
  wrapLines: true,
  collapseDuplicates: false,
};

/**
 * The viewer settings, remembered in the browser's local storage so they
 * survive navigation and reloads.
 */
export function useLogViewerSettings() {
  const [settings, setSettings] = useState<LogViewerSettings>(readSettings);

  useEffect(() => {
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(settings));
    } catch {
      // storage full or disabled: the settings simply do not persist
    }
  }, [settings]);

  function update(patch: Partial<LogViewerSettings>) {
    setSettings((current) => ({ ...current, ...patch }));
  }

  return [settings, update] as const;
}

function readSettings(): LogViewerSettings {
  try {
    const stored = localStorage.getItem(STORAGE_KEY);
    if (!stored) {
      return DEFAULT_LOG_VIEWER_SETTINGS;
    }
    const parsed = JSON.parse(stored) as Partial<LogViewerSettings>;
    return { ...DEFAULT_LOG_VIEWER_SETTINGS, ...pickKnown(parsed) };
  } catch {
    return DEFAULT_LOG_VIEWER_SETTINGS;
  }
}

function pickKnown(value: Record<string, unknown>): Partial<LogViewerSettings> {
  const known: (keyof LogViewerSettings)[] = [
    'lineCount',
    'sinceMinutes',
    'autoRefresh',
    'refreshRate',
    'showTime',
    'showDates',
    'wrapLines',
    'collapseDuplicates',
  ];
  return Object.fromEntries(
    known
      .filter(
        (key) =>
          key in value &&
          typeof value[key] === typeof DEFAULT_LOG_VIEWER_SETTINGS[key]
      )
      .map((key) => [key, value[key]])
  );
}
