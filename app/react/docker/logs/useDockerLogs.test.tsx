import { act, waitFor } from '@testing-library/react';
import { renderHook } from '@testing-library/react-hooks';
import { http, HttpResponse } from 'msw';

import { server } from '@/setup-tests/server';

import { toDockerTimestamp } from './fetchDockerLogs';
import { useDockerLogs } from './useDockerLogs';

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

type Behaviour = (params: URLSearchParams) => string[] | 'error';

function mockLogs(behaviour: Behaviour) {
  const requests: URLSearchParams[] = [];
  server.use(
    http.get(requestUrl, ({ request }) => {
      const params = new URL(request.url).searchParams;
      requests.push(params);
      const lines = behaviour(params);
      if (lines === 'error') {
        return HttpResponse.json({ message: 'boom' }, { status: 500 });
      }
      return new HttpResponse(frames(...lines), {
        headers: {
          'Content-Type': 'application/vnd.docker.multiplexed-stream',
        },
      });
    })
  );
  return requests;
}

const settings = {
  url,
  tty: false,
  enabled: true,
  lineCount: 2,
  since: '',
  autoRefresh: false,
  refreshRate: 3,
};

describe('useDockerLogs', () => {
  it('loads the window and reports whether older lines exist', async () => {
    mockLogs(() => ['2026-12-13T01:02:03Z one', '2026-12-13T01:02:04Z two']);

    const { result } = renderHook(() => useDockerLogs(settings));

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });
    expect(result.current.lines.map((line) => line.text)).toEqual([
      '2026-12-13T01:02:03Z one',
      '2026-12-13T01:02:04Z two',
    ]);
    expect(result.current.hasEarlier).toBe(true);
    expect(result.current.error).toBeNull();
    expect(result.current.lastUpdated).toBeInstanceOf(Date);
  });

  it('fetches nothing when the logs are disabled', async () => {
    const requests = mockLogs(() => ['2026-12-13T01:02:03Z one']);

    const { result } = renderHook(() =>
      useDockerLogs({ ...settings, enabled: false })
    );

    expect(result.current.loading).toBe(false);
    expect(result.current.lines).toEqual([]);
    expect(requests).toHaveLength(0);
  });

  it('passes the fetch preset to Docker as unix seconds and asks for timestamps', async () => {
    const requests = mockLogs(() => ['2026-12-13T01:02:03Z one']);

    const { result } = renderHook(() =>
      useDockerLogs({ ...settings, since: '2026-12-13T00:00:00.000Z' })
    );

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });
    expect(requests[0].get('since')).toBe(
      String(Date.parse('2026-12-13T00:00:00.000Z') / 1000)
    );
    expect(requests[0].get('timestamps')).toBe('1');
    expect(requests[0].get('tail')).toBe('2');
  });

  it('reloads the whole window on refresh', async () => {
    let call = 0;
    const requests = mockLogs(() => {
      call += 1;
      return call === 1
        ? ['2026-12-13T01:02:03Z one']
        : ['2026-12-13T01:02:04Z two'];
    });

    const { result } = renderHook(() => useDockerLogs(settings));

    await waitFor(() => {
      expect(result.current.lines.length).toBe(1);
    });
    await act(async () => {
      result.current.refresh();
    });

    expect(result.current.lines.map((line) => line.text)).toEqual([
      '2026-12-13T01:02:04Z two',
    ]);
    expect(requests).toHaveLength(2);
    expect(requests[1].get('since')).toBeNull();
  });

  it('loads the lines before the first one by time range', async () => {
    const requests = mockLogs((params) =>
      params.get('until')
        ? [
            '2026-12-13T01:02:01Z zero',
            '2026-12-13T01:02:02Z half',
            '2026-12-13T01:02:03Z one',
          ]
        : ['2026-12-13T01:02:03Z one', '2026-12-13T01:02:04Z two']
    );

    const { result } = renderHook(() => useDockerLogs(settings));

    await waitFor(() => {
      expect(result.current.hasEarlier).toBe(true);
    });
    await act(async () => {
      result.current.loadEarlier();
    });
    await waitFor(() => {
      expect(result.current.loadingEarlier).toBe(false);
    });

    expect(requests[1].get('until')).toBe(
      `${Date.parse('2026-12-13T01:02:03Z') / 1000}.000000000`
    );
    // the window spans one second, so the range before it is one second wide
    expect(requests[1].get('since')).toBe(
      `${Date.parse('2026-12-13T01:02:02Z') / 1000}.000000000`
    );
    expect(requests[1].get('tail')).toBeNull();
    expect(result.current.lines.map((line) => line.text)).toEqual([
      '2026-12-13T01:02:01Z zero',
      '2026-12-13T01:02:02Z half',
      '2026-12-13T01:02:03Z one',
      '2026-12-13T01:02:04Z two',
    ]);
    expect(result.current.hasEarlier).toBe(true);
  });

  it('widens the time range when the period before the window was quiet', async () => {
    const requests = mockLogs((params) =>
      params.get('until')
        ? ['2026-12-13T01:01:59Z sparse']
        : ['2026-12-13T01:02:03Z one', '2026-12-13T01:02:04Z two']
    );

    const { result } = renderHook(() =>
      useDockerLogs({ ...settings, lineCount: 100 })
    );

    await waitFor(() => {
      expect(result.current.lines).toHaveLength(2);
    });
    await act(async () => {
      result.current.loadEarlier();
    });
    await waitFor(() => {
      expect(result.current.loadingEarlier).toBe(false);
    });

    expect(requests).toHaveLength(4);
    const sinces = requests
      .slice(1)
      .map((params) => Number(params.get('since')?.split('.')[0]));
    const first = Date.parse('2026-12-13T01:02:03Z') / 1000;
    expect(sinces).toEqual([first - 1, first - 4, first - 16]);
    expect(result.current.lines.map((line) => line.text)).toEqual([
      '2026-12-13T01:01:59Z sparse',
      '2026-12-13T01:02:03Z one',
      '2026-12-13T01:02:04Z two',
    ]);
  });

  it('polls with since set to the last timestamp and appends the new lines only', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const requests = mockLogs((params) =>
        params.get('since')
          ? ['2026-12-13T01:02:03Z one', '2026-12-13T01:02:04Z two']
          : ['2026-12-13T01:02:02Z zero', '2026-12-13T01:02:03Z one']
      );

      const { result } = renderHook(() =>
        useDockerLogs({
          ...settings,
          lineCount: 10,
          autoRefresh: true,
          refreshRate: 0.05,
        })
      );

      await waitFor(() => {
        expect(result.current.lines.length).toBe(3);
      });

      expect(requests.length).toBeGreaterThan(1);
      // Docker only accepts unix timestamps for since: seconds.nanoseconds
      expect(requests[1].get('since')).toMatch(/^\d+\.000000000$/);
      expect(Number(requests[1].get('since')?.split('.')[0])).toBe(
        Date.parse('2026-12-13T01:02:03Z') / 1000
      );
      expect(result.current.lines.map((line) => line.text)).toEqual([
        '2026-12-13T01:02:02Z zero',
        '2026-12-13T01:02:03Z one',
        '2026-12-13T01:02:04Z two',
      ]);
    } finally {
      vi.useRealTimers();
    }
  });

  it('reports the error and keeps the loaded lines', async () => {
    let call = 0;
    mockLogs(() => {
      call += 1;
      return call === 1 ? ['2026-12-13T01:02:03Z one'] : 'error';
    });

    const { result } = renderHook(() => useDockerLogs(settings));

    await waitFor(() => {
      expect(result.current.lines.length).toBe(1);
    });
    await act(async () => {
      result.current.refresh();
    });

    // the message comes from the JSON body of the failed request
    expect(result.current.error).toContain('boom');
    expect(result.current.lines.length).toBe(1);
    expect(result.current.loading).toBe(false);
  });
});

describe('toDockerTimestamp', () => {
  it('converts RFC 3339 Nano timestamps into unix seconds and nanoseconds', () => {
    expect(toDockerTimestamp('2026-12-13T01:02:03.123456789Z')).toBe(
      `${Date.parse('2026-12-13T01:02:03Z') / 1000}.123456789`
    );
    expect(toDockerTimestamp('2026-12-13T01:02:03Z')).toBe(
      `${Date.parse('2026-12-13T01:02:03Z') / 1000}.000000000`
    );
  });

  it('passes unix timestamps through', () => {
    expect(toDockerTimestamp(1797158211)).toBe('1797158211');
    expect(toDockerTimestamp('1797158211.5')).toBe('1797158211.5');
  });
});
