import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';

import { server } from '@/setup-tests/server';
import { mockClipboard } from '@/react/test-utils/clipboard';
import { withTestQueryProvider } from '@/react/test-utils/withTestQuery';
import { withUserProvider } from '@/react/test-utils/withUserProvider';
import { withTestRouter } from '@/react/test-utils/withRouter';
import { UserViewModel } from '@/portainer/models/user';

import { DockerLogsView } from './DockerLogsView';

vi.mock('file-saver', () => ({ saveAs: vi.fn() }));

// the Docker proxy URL without the /api prefix that the axios instance adds
const url = '/endpoints/1/docker/containers/abc/logs';
const requestUrl = '/api/endpoints/1/docker/containers/abc/logs';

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

function renderView(
  props: Partial<React.ComponentProps<typeof DockerLogsView>> = {},
  handler: Parameters<typeof server.use>[0] = http.get(
    requestUrl,
    () =>
      new HttpResponse(
        frames(
          '2026-12-13T01:02:03Z info: started',
          '2026-12-13T01:02:04Z error: boom',
          '2026-12-13T01:02:05Z warn: flapping'
        ),
        {
          headers: {
            'Content-Type': 'application/vnd.docker.multiplexed-stream',
          },
        }
      )
  )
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
      fullLogUrl={({ timestamps }) =>
        `/api/endpoints/1/containers/abc/logs/text?timestamps=${timestamps ? 1 : 0}`
      }
      {...props}
    />
  );
}

describe('DockerLogsView', () => {
  it('renders the log lines without the timestamps and the download link', async () => {
    renderView();

    const viewer = await screen.findByTestId('log-viewer');
    await waitFor(() => {
      expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(3);
    });
    expect(viewer.textContent).toContain('info: started');
    expect(viewer.textContent).not.toContain('2026-12-13T01:02:03Z');

    expect(screen.getByTestId('logs-download-full').getAttribute('href')).toBe(
      '/api/endpoints/1/containers/abc/logs/text?timestamps=0'
    );
  });

  it('filters by search and by errors only, with the match count', async () => {
    renderView();
    await waitFor(() => {
      expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(3);
    });

    fireEvent.change(screen.getByTestId('logs-search'), {
      target: { value: 'ERROR' },
    });
    expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(1);
    expect(screen.getByText('1 matches')).toBeInTheDocument();

    fireEvent.click(screen.getByTestId('logs-search-clear'));
    fireEvent.click(screen.getByTestId('logs-errors-only'));
    expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(1);
    expect(screen.getByTestId('log-viewer-line').textContent).toContain(
      'error: boom'
    );
  });

  it('shows the timestamps when switched on', async () => {
    renderView();
    await waitFor(() => {
      expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(3);
    });

    fireEvent.click(screen.getByTestId('logs-auto-refresh')); // pause the updates
    fireEvent.click(screen.getByTestId('logs-display-timestamps'));

    expect(screen.getAllByTestId('log-viewer-line')[0].textContent).toContain(
      '2026-12-13T01:02:03Z'
    );
  });

  it('reloads with the requested number of lines', async () => {
    let tail: string | null = null;
    renderView(
      {},
      http.get(requestUrl, ({ request }) => {
        tail = new URL(request.url).searchParams.get('tail');
        return new HttpResponse(frames('2026-12-13T01:02:03Z info: started'), {
          headers: {
            'Content-Type': 'application/vnd.docker.multiplexed-stream',
          },
        });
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
  });

  it('copies the visible lines', async () => {
    mockClipboard();
    renderView();
    await waitFor(() => {
      expect(screen.getAllByTestId('log-viewer-line')).toHaveLength(3);
    });

    fireEvent.click(screen.getByTestId('logs-copy'));

    await waitFor(() => {
      expect(navigator.clipboard.writeText).toHaveBeenCalledWith(
        'info: started\nerror: boom\nwarn: flapping'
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
