import { Span } from '@/docker/helpers/logHelper/types';

export type LogLine = {
  /** unique within a loaded buffer: the Docker timestamp and the position in the response */
  id: string;
  /** RFC 3339 Nano timestamp Docker prefixes every line with, without the trailing space */
  timestamp?: string;
  /** the complete line, including the timestamp */
  text: string;
  /** the line split into colored spans, including the timestamp */
  spans: Span[];
};
