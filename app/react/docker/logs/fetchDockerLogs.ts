import _ from 'lodash';

import axios, { parseAxiosError } from '@/portainer/services/axios/axios';

import { withAgentTargetHeader } from '../proxy/queries/utils';

import { demuxDockerStream, parseLogLines } from './parseDockerLogs';
import { LogLine } from './types';

export type DockerLogsParams = {
  /** unix seconds or RFC 3339 date: only logs since then */
  since?: string | number;
  /** unix seconds or RFC 3339 date: only logs before then */
  until?: string | number;
  /** number of lines from the end of the log; all when omitted */
  tail?: number;
  /** the container logs raw text instead of the multiplexed stream */
  tty: boolean;
  /** node of an agent environment */
  nodeName?: string;
};

/**
 * Converts the RFC 3339 Nano timestamp Docker prints in front of every
 * line into the unix "seconds.nanoseconds" form its since/until
 * parameters accept; unix timestamps pass through unchanged.
 */
export function toDockerTimestamp(timestamp: string | number): string {
  const match = String(timestamp).match(
    /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})(?:\.(\d{1,9}))?(Z|[+-]\d{2}:\d{2})$/
  );
  if (!match) {
    return String(timestamp);
  }

  const [, seconds, fraction = '', zone] = match;
  const unix = Math.floor(Date.parse(`${seconds}${zone}`) / 1000);
  return `${unix}.${fraction.padEnd(9, '0')}`;
}

/**
 * Fetches container, service or task logs from the Docker proxy and returns
 * them as lines. Timestamps are always requested: they identify the lines
 * for incremental updates and are hidden by the viewer when switched off.
 */
export async function fetchDockerLogs(
  url: string,
  params: DockerLogsParams
): Promise<LogLine[]> {
  try {
    const { data } = await axios.get<ArrayBuffer>(url, {
      responseType: 'arraybuffer',
      headers: withAgentTargetHeader(params.nodeName),
      params: _.pickBy(
        {
          stdout: 1,
          stderr: 1,
          timestamps: 1,
          since: params.since && toDockerTimestamp(params.since),
          until: params.until && toDockerTimestamp(params.until),
          tail: params.tail,
        },
        (value) => value !== undefined && value !== ''
      ),
    });

    return parseLogLines(demuxDockerStream(data, params.tty));
  } catch (e) {
    throw describeError(e);
  }
}

function describeError(e: unknown): Error {
  // the body of a failed logs request is an ArrayBuffer, which the generic
  // axios error parser cannot read
  const data = (e as { response?: { data?: unknown } })?.response?.data;
  if (data instanceof ArrayBuffer) {
    const text = new TextDecoder().decode(data);
    try {
      const json = JSON.parse(text) as { message?: string; details?: string };
      if (json.message) {
        return new Error(
          json.details ? `${json.message}: ${json.details}` : json.message
        );
      }
    } catch {
      // not JSON
    }
    if (text) {
      return new Error(text.slice(0, 200));
    }
  }

  return parseAxiosError(e, 'Unable to retrieve logs');
}

/**
 * The plain text export of a container's logs, served by the fork as an
 * attachment; `since` is passed to Docker as unix seconds.
 */
export function buildContainerLogsTextUrl(
  environmentId: number,
  containerId: string,
  { timestamps, since }: { timestamps: boolean; since?: string }
) {
  const params = new URLSearchParams();
  params.set('timestamps', timestamps ? '1' : '0');
  if (since) {
    params.set('since', `${Math.floor(Date.parse(since) / 1000)}`);
  }

  return `/api/endpoints/${environmentId}/containers/${encodeURIComponent(
    containerId
  )}/logs/text?${params.toString()}`;
}
