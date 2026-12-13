import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { saveAs } from 'file-saver';

import { server } from '@/setup-tests/server';
import { mockClipboard } from '@/react/test-utils/clipboard';
import { withTestQueryProvider } from '@/react/test-utils/withTestQuery';
import { withUserProvider } from '@/react/test-utils/withUserProvider';
import { withTestRouter } from '@/react/test-utils/withRouter';
import { UserViewModel } from '@/portainer/models/user';

import { DockerLogsView } from './DockerLogsView';
import { DEFAULT_LOG_VIEWER_SETTINGS } from './useLogViewerSettings';

vi.mock('file-saver', () => ({ saveAs: vi.fn() }));

// the Docker proxy URL without the /api prefix that the axios instance adds
const url = '/endpoints/1/docker/containers/abc/logs';
const requestUrl = '/api/endpoints/1/docker/containers/abc/logs';

const LINES = [
  '2026-12-13T01:02:03Z info: started',
  '2026-12-13T01:02:04Z error: boom',
  '2026-12-13T01:02:05Z warn: flapping',
];

function frames(...lines: string[]) {
  const encoder = new TextEncoder();
  const payloads = lines.map((line) => encoder.encode(`${line}\n`));
  const bytes = new Uint8Array(
    payloads.reduce((sum, p) => sum + p.length + 8, 0)
  );
  const view = new DataView(bytes.buffer);
  let offset = 0;
  for (const payload of payloads) {
    bytes[offset] = 1;
    view.setUint32(offset + 4, payload.length);
    bytes.set(payload, offset + 8);
    offset += 8 + payload.length;
  }
  return bytes.buffer;
}

function respond(...lines: string[]) {
  return new HttpResponse(frames(...lines), {
    headers: { 'Content-Type': 'application/vnd.docker.multiplexed-stream' },
  });
}

type Handler = Parameters<typeof server.use>[0];

function renderView(
  props: Partial<React.ComponentProps<typeof DockerLogsView>> = {},
  handler: Handler = http.get(requestUrl, () => respond(...LINES))
) {
  server.use(handler);

  const View = withTestQueryProvider(
    withUserProvider(
      withTestRouter(DockerLogsView),
      new UserViewModel({ Username: 'admin' })
    )
  );

  return render(
    <View
      title="Container logs"
      breadcrumbs="Logs"
      resourceName="web"
      url={url}
      tty={false}
      enabled
      fullLogUrl={({ timestamps, since }) =>
        `/api/endpoints/1/containers/abc/logs/text?timestamps=${timestamps ? 1 : 0}${since ? `&since=${since}` : ''}`
      }
      {...props}
    />
  );
}

function openMenu(dataCy: string) {
  fireEvent.click(screen.getByTestId(dataCy));
  return screen.getByRole('menu');
}

beforeEach(() => {
  localStorage.clear();
});

describe('DockerLogsView', () => {
  it('renders the lines with a time column and the actions in the page header', async () => {
    renderView();

    await waitFor(() => {
      expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(3);
    });

    const [first, second] = screen.getAllByTestId('log-viewer-line');
    expect(first.querySelector('.log_time')?.textContent).toMatch(
      /^\d{2}:\d{2}:\d{2}$/
    );
    expect(first.querySelector('.log_message')?.textContent).toBe(
      'info: started'
    );
    expect(second.querySelector('.log_highlight-error')?.textContent).toBe(
      'error'
    );

    expect(screen.getByTestId('logs-loaded-count').textContent).toBe(
      '3 lines loaded'
    );
    expect(screen.getByTestId('logs-copy')).toBeInTheDocument();
    expect(screen.queryByTestId('logs-load-earlier')).toBeNull();
    expect(screen.getByTestId('logs-auto-refresh')).toHaveAttribute(
      'title',
      'Pause auto-refresh'
    );
  });

  it('exports the visible lines and the full log from the Export menu', async () => {
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, 'click')
      .mockImplementation(() => undefined);
    renderView();
    await waitFor(() => {
      expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(3);
    });

    // the Export button sits at the right edge of the page: its menu opens
    // right-aligned so it stays inside the viewport
    expect(screen.getByTestId('logs-export-menu').parentElement).toHaveClass(
      'log-viewer-menu-right'
    );
    let menu = openMenu('logs-export-menu');
    fireEvent.click(
      within(menu).getByTestId('logs-export-menu-download-visible-lines')
    );
    expect(saveAs).toHaveBeenCalledWith(expect.any(Blob), 'web_logs.txt');

    menu = openMenu('logs-export-menu');
    fireEvent.click(
      within(menu).getByTestId('logs-export-menu-download-full-log')
    );
    expect(click).toHaveBeenCalled();
    const link = click.mock.instances[0] as HTMLAnchorElement;
    expect(link.href).toContain(
      '/api/endpoints/1/containers/abc/logs/text?timestamps=1'
    );
    expect(link.download).toBe('web_full.log');
  });

  it('filters by search and by errors only, with the match count', async () => {
    renderView();
    await waitFor(() => {
      expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(3);
    });

    fireEvent.change(screen.getByTestId('logs-search'), {
      target: { value: 'BOOM' },
    });
    expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(1);
    expect(
      screen
        .getByTestId('log-viewer-line')
        .querySelector('.log_highlight-search')?.textContent
    ).toBe('boom');
    expect(screen.getByTestId('logs-match-count').textContent).toBe(
      '1 matches'
    );

    fireEvent.click(screen.getByTestId('logs-search-clear'));
    fireEvent.click(screen.getByTestId('logs-errors-only'));
    expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(1);
    expect(screen.getByTestId('log-viewer-line').textContent).toContain(
      'error: boom'
    );
  });

  it('focuses the filter with "/" and clears it with Escape', async () => {
    renderView();
    await waitFor(() => {
      expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(3);
    });

    fireEvent.keyDown(document, { key: '/' });
    expect(screen.getByTestId('logs-search')).toHaveFocus();

    fireEvent.change(screen.getByTestId('logs-search'), {
      target: { value: 'warn' },
    });
    fireEvent.keyDown(screen.getByTestId('logs-search'), { key: 'Escape' });
    expect(screen.getByTestId('logs-search')).toHaveValue('');
  });

  it('reloads with the requested number of lines and remembers the setting', async () => {
    let tail: string | null = null;
    renderView(
      {},
      http.get(requestUrl, ({ request }) => {
        tail = new URL(request.url).searchParams.get('tail');
        return respond(...LINES);
      })
    );

    await waitFor(() => {
      expect(tail).toBe('100');
    });
    fireEvent.change(screen.getByTestId('logs-line-count'), {
      target: { value: '1000' },
    });

    await waitFor(() => {
      expect(tail).toBe('1000');
    });
    expect(
      JSON.parse(
        localStorage.getItem('portainer.docker.logViewer.settings') ?? '{}'
      )
    ).toMatchObject({ lineCount: 1000 });
  });

  it('reads the remembered settings', async () => {
    localStorage.setItem(
      'portainer.docker.logViewer.settings',
      JSON.stringify({
        ...DEFAULT_LOG_VIEWER_SETTINGS,
        autoRefresh: false,
        showTime: false,
        wrapLines: false,
      })
    );
    renderView();
    await waitFor(() => {
      expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(3);
    });

    expect(screen.getByTestId('logs-auto-refresh')).toHaveAttribute(
      'title',
      'Resume auto-refresh'
    );
    expect(screen.getByTestId('log-viewer')).not.toHaveClass('wrap_lines');
    expect(document.querySelector('.log_time')).toBeNull();
  });

  it('toggles wrap lines, time and dates from the View menu', async () => {
    renderView();
    await waitFor(() => {
      expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(3);
    });
    expect(screen.getByTestId('log-viewer')).toHaveClass('wrap_lines');

    let menu = openMenu('logs-view-menu');
    fireEvent.click(within(menu).getByTestId('logs-view-menu-wrap-lines'));
    expect(screen.getByTestId('log-viewer')).not.toHaveClass('wrap_lines');

    menu = openMenu('logs-view-menu');
    fireEvent.click(within(menu).getByTestId('logs-view-menu-show-dates'));
    expect(document.querySelector('.log_time')?.textContent).toMatch(
      /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/
    );
  });

  it('collapses consecutive duplicates with a count and expands them', async () => {
    renderView(
      {},
      http.get(requestUrl, () =>
        respond(
          '2026-12-13T01:02:03Z retry',
          '2026-12-13T01:02:04Z retry',
          '2026-12-13T01:02:05Z done',
          '2026-12-13T01:02:06Z retry'
        )
      )
    );
    await waitFor(() => {
      expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(4);
    });

    const menu = openMenu('logs-view-menu');
    fireEvent.click(
      within(menu).getByTestId('logs-view-menu-collapse-duplicates')
    );

    expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(2);
    expect(screen.getByTestId('log-viewer-expand-group').textContent).toBe(
      '×2'
    );

    fireEvent.click(screen.getByTestId('log-viewer-expand-group'));
    expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(4);
    expect(screen.queryByTestId('log-viewer-expand-group')).toBeNull();
  });

  it('selects lines with click, shift click and ctrl click, and copies them', async () => {
    mockClipboard();
    renderView();
    await waitFor(() => {
      expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(3);
    });
    const [first, second, third] = screen.getAllByTestId('log-viewer-line');

    fireEvent.click(first);
    expect(screen.getByTestId('logs-selection').textContent).toContain(
      '1 lines selected'
    );
    fireEvent.click(third, { shiftKey: true });
    expect(screen.getByTestId('logs-selection').textContent).toContain(
      '3 lines selected'
    );
    fireEvent.click(second, { ctrlKey: true });
    expect(screen.getByTestId('logs-selection').textContent).toContain(
      '2 lines selected'
    );

    fireEvent.click(screen.getByTestId('logs-copy-selection'));
    await waitFor(() => {
      expect(navigator.clipboard.writeText).toHaveBeenCalledWith(
        '2026-12-13T01:02:03Z info: started\n2026-12-13T01:02:05Z warn: flapping'
      );
    });

    fireEvent.click(screen.getByTestId('logs-unselect'));
    expect(screen.queryByTestId('logs-selection')).toBeNull();
  });

  it('offers the lines that arrived while the user scrolled up', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      localStorage.setItem(
        'portainer.docker.logViewer.settings',
        JSON.stringify({ ...DEFAULT_LOG_VIEWER_SETTINGS, refreshRate: 0.05 })
      );
      renderView(
        {},
        http.get(requestUrl, ({ request }) =>
          new URL(request.url).searchParams.get('since')
            ? respond('2026-12-13T01:02:06Z late arrival')
            : respond(...LINES)
        )
      );
      await waitFor(() => {
        expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(3);
      });

      // the user reads higher up: not pinned any more
      const viewer = screen.getByTestId('log-viewer');
      Object.defineProperty(viewer, 'scrollHeight', {
        configurable: true,
        value: 5000,
      });
      Object.defineProperty(viewer, 'clientHeight', {
        configurable: true,
        value: 500,
      });
      fireEvent.scroll(viewer, { target: { scrollTop: 0 } });

      const pill = await screen.findByTestId(
        'logs-jump-to-latest',
        {},
        { timeout: 5000 }
      );
      expect(pill.textContent).toContain('1 new lines');

      fireEvent.click(pill);
      expect(screen.queryByTestId('logs-jump-to-latest')).toBeNull();
      await waitFor(() => {
        expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(4);
      });
    } finally {
      vi.useRealTimers();
    }
  });

  it('pauses and resumes auto-refresh from the status bar', async () => {
    renderView();
    await waitFor(() => {
      expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(3);
    });

    fireEvent.click(screen.getByTestId('logs-auto-refresh'));
    expect(screen.getByTestId('logs-auto-refresh')).toHaveAttribute(
      'title',
      'Resume auto-refresh'
    );
    expect(screen.queryByTestId('logs-refresh-rate')).toBeNull();
  });

  it('requests fullscreen for the widget and falls back to a maximized widget', async () => {
    const requestFullscreen = vi.fn().mockRejectedValue(new Error('denied'));
    renderView();
    await waitFor(() => {
      expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(3);
    });
    Object.defineProperty(
      screen.getByTestId('logs-widget'),
      'requestFullscreen',
      { configurable: true, value: requestFullscreen }
    );

    fireEvent.click(screen.getByTestId('logs-fullscreen'));
    await waitFor(() => {
      expect(screen.getByTestId('logs-widget')).toHaveClass(
        'log-viewer_widget_fullscreen'
      );
    });

    fireEvent.keyDown(document, { key: 'Escape' });
    await waitFor(() => {
      expect(screen.getByTestId('logs-widget')).not.toHaveClass(
        'log-viewer_widget_fullscreen'
      );
    });
  });

  it('shows the error with a retry button instead of failing silently', async () => {
    renderView(
      {},
      http.get(requestUrl, () =>
        HttpResponse.json({ message: 'driver unavailable' }, { status: 500 })
      )
    );

    expect(
      await screen.findByText(/Unable to retrieve logs/)
    ).toBeInTheDocument();
    expect(screen.getByTestId('logs-retry')).toBeInTheDocument();
  });

  it('renders the disabled message instead of the viewer', () => {
    renderView({ enabled: false, disabledMessage: 'logging is off' });

    expect(screen.getByText('logging is off')).toBeInTheDocument();
    expect(screen.queryByTestId('log-viewer')).toBeNull();
  });
});
