package endpoints

import (
	"bufio"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/rs/zerolog/log"

	portaineree "github.com/portainer/portainer/api"
	"github.com/portainer/portainer/api/http/proxy/factory/docker"
	"github.com/portainer/portainer/api/logs"
	httperror "github.com/portainer/portainer/pkg/libhttp/error"
	"github.com/portainer/portainer/pkg/libhttp/request"
)

const (
	// containerLogsTextMaxContext bounds the context parameter, so the ring
	// buffer of preceding lines stays small for very long lines.
	containerLogsTextMaxContext = 200

	// containerLogsTextMaxLineLength is the read buffer used for the log
	// stream; a single line longer than this is written as several lines.
	containerLogsTextMaxLineLength = 1 << 20

	// containerLogsTextFlushInterval is the amount of text written between
	// two flushes, so a browser shows download progress on huge exports.
	containerLogsTextFlushInterval = 1 << 20
)

// containerLogsTextOptions are the query parameters of the text export.
type containerLogsTextOptions struct {
	showStdout bool
	showStderr bool
	timestamps bool
	since      string
	until      string
	tail       string
	pattern    *regexp.Regexp
	context    int
	maxLines   int
}

func parseContainerLogsTextOptions(r *http.Request) (*containerLogsTextOptions, error) {
	query := r.URL.Query()

	opts := &containerLogsTextOptions{
		showStdout: true,
		showStderr: true,
		timestamps: true,
		tail:       "all",
	}

	for name, target := range map[string]*bool{
		"stdout":     &opts.showStdout,
		"stderr":     &opts.showStderr,
		"timestamps": &opts.timestamps,
	} {
		if !query.Has(name) {
			continue
		}
		value, err := strconv.ParseBool(query.Get(name))
		if err != nil {
			return nil, fmt.Errorf("%s must be a boolean", name)
		}
		*target = value
	}
	if !opts.showStdout && !opts.showStderr {
		return nil, errors.New("stdout and stderr cannot both be disabled")
	}

	for _, name := range []string{"since", "until"} {
		value := query.Get(name)
		if value == "" {
			continue
		}
		if _, err := strconv.ParseInt(value, 10, 64); err != nil {
			if _, err := time.Parse(time.RFC3339Nano, value); err != nil {
				return nil, fmt.Errorf("%s must be unix seconds or an RFC 3339 timestamp", name)
			}
		}
		if name == "since" {
			opts.since = value
		} else {
			opts.until = value
		}
	}

	if query.Has("tail") {
		tail := query.Get("tail")
		if tail != "all" {
			lines, err := strconv.Atoi(tail)
			if err != nil || lines <= 0 {
				return nil, errors.New("tail must be \"all\" or a positive number of lines")
			}
		}
		opts.tail = tail
	}

	if pattern := query.Get("grep"); pattern != "" {
		if ignoreCase, _ := strconv.ParseBool(query.Get("ignoreCase")); ignoreCase {
			pattern = "(?i)" + pattern
		}
		compiled, err := regexp.Compile(pattern)
		if err != nil {
			return nil, fmt.Errorf("grep must be a valid regular expression: %w", err)
		}
		opts.pattern = compiled
	}

	if query.Has("context") {
		lines, err := strconv.Atoi(query.Get("context"))
		if err != nil || lines < 0 || lines > containerLogsTextMaxContext {
			return nil, fmt.Errorf("context must be between 0 and %d", containerLogsTextMaxContext)
		}
		opts.context = lines
	}

	if query.Has("maxLines") {
		lines, err := strconv.Atoi(query.Get("maxLines"))
		if err != nil || lines < 0 {
			return nil, errors.New("maxLines must be a positive number of lines or 0")
		}
		opts.maxLines = lines
	}

	return opts, nil
}

// @id endpointContainerLogsText
// @summary Export container logs as plain text
// @description Streams the logs of a Docker container as a plain text attachment with optional server-side filtering.
// @description Unlike `GET /api/endpoints/{id}/docker/containers/{id}/logs` the Docker stream headers are removed, so the output is directly readable. `since`, `until` and `tail` are passed to Docker (unix seconds or RFC 3339 timestamps). `grep` is a Go regular expression matched against every line, including the timestamp when `timestamps=1`; `context` adds that many lines before and after each match and `maxLines` caps the number of written lines (0 means no cap). The response is streamed and flushed while Docker is still reading, so containers with gigabytes of logs can be downloaded or searched without loading them into memory; the response is gzipped when the client accepts it. Lines longer than 1 MiB are written as several lines.
// @description **Access policy**: authenticated. Read-only and Power API tokens are allowed. The same container access check as the Docker proxy applies (resource controls, including those inherited from the service or stack): a container the caller cannot access is reported as not found.
// @tags endpoints
// @security ApiKeyAuth
// @security jwt
// @produce text/plain
// @param id path int true "endpoint identifier"
// @param containerId path string true "container identifier (name or id)"
// @param stdout query bool false "include stdout (default true)"
// @param stderr query bool false "include stderr (default true)"
// @param timestamps query bool false "prefix every line with its RFC 3339 Nano timestamp (default true)"
// @param since query string false "only logs since this unix timestamp or RFC 3339 date"
// @param until query string false "only logs before this unix timestamp or RFC 3339 date"
// @param tail query string false "number of lines from the end of the log, or all (default all)"
// @param grep query string false "Go regular expression; only matching lines are written"
// @param ignoreCase query bool false "match grep case-insensitively (default false)"
// @param context query int false "lines of context before and after each grep match, 0 to 200 (default 0)"
// @param maxLines query int false "stop after this many lines, 0 means no limit (default 0)"
// @success 200 {file} string "plain text log export"
// @failure 400 "Invalid request"
// @failure 403 "Permission denied"
// @failure 404 "environment or container not found, or container not accessible"
// @failure 500 "Server error"
// @router /endpoints/{id}/containers/{containerId}/logs/text [get]
func (handler *Handler) endpointContainerLogsText(w http.ResponseWriter, r *http.Request) *httperror.HandlerError {
	endpointID, err := request.RetrieveNumericRouteVariableValue(r, "id")
	if err != nil {
		return httperror.BadRequest("Invalid environment identifier route variable", err)
	}

	containerRef, err := request.RetrieveRouteVariableValue(r, "containerId")
	if err != nil {
		return httperror.BadRequest("Invalid container identifier route variable", err)
	}

	opts, err := parseContainerLogsTextOptions(r)
	if err != nil {
		return httperror.BadRequest("Invalid request", err)
	}

	endpoint, err := handler.DataStore.Endpoint().Endpoint(portaineree.EndpointID(endpointID))
	if handler.DataStore.IsErrObjectNotFound(err) {
		return httperror.NotFound("Unable to find an environment with the specified identifier inside the database", err)
	} else if err != nil {
		return httperror.InternalServerError("Unable to find an environment with the specified identifier inside the database", err)
	}

	if err := handler.requestBouncer.AuthorizedEndpointOperation(r, endpoint); err != nil {
		return httperror.Forbidden("Permission denied to access environment", err)
	}

	ctx := r.Context()

	dockerClient, err := handler.DockerClientFactory.CreateClient(endpoint, "", nil)
	if err != nil {
		return httperror.InternalServerError("Error creating docker client", err)
	}
	defer logs.CloseAndLogErr(dockerClient)

	info, err := dockerClient.ContainerInspect(ctx, containerRef)
	if cerrdefs.IsNotFound(err) {
		return httperror.NotFound("container not found", nil)
	} else if err != nil {
		return httperror.InternalServerError("Error looking up container", err)
	}

	// the Docker proxy access check, including resource controls inherited
	// from the service or stack: an inaccessible container is not found
	transport, err := docker.NewTransport(&docker.TransportParameters{
		Endpoint:            endpoint,
		DataStore:           handler.DataStore,
		DockerClientFactory: handler.DockerClientFactory,
	}, nil, nil, nil)
	if err != nil {
		return httperror.InternalServerError("Error creating docker transport", err)
	}
	accessibleID, err := transport.ResolveAccessibleContainerID(r, "", info.ID)
	if err != nil {
		return httperror.InternalServerError("Unable to verify access to the container", err)
	}
	if accessibleID == "" {
		return httperror.NotFound("container not found", nil)
	}

	logsReader, err := dockerClient.ContainerLogs(ctx, info.ID, container.LogsOptions{
		ShowStdout: opts.showStdout,
		ShowStderr: opts.showStderr,
		Since:      opts.since,
		Until:      opts.until,
		Timestamps: opts.timestamps,
		Tail:       opts.tail,
	})
	if cerrdefs.IsNotFound(err) {
		return httperror.NotFound("container not found", nil)
	} else if err != nil {
		return httperror.InternalServerError("Error retrieving container logs", err)
	}
	defer logs.CloseAndLogErr(logsReader)

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, containerLogsTextFilename(info.Name, time.Now())))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// reverse proxies must not buffer a multi-gigabyte download
	w.Header().Set("X-Accel-Buffering", "no")

	var out io.Writer = w
	closeOut := func() error { return nil }
	flush := func() {}
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		gzipWriter := gzip.NewWriter(w)
		out = gzipWriter
		closeOut = gzipWriter.Close
		flush = func() {
			_ = gzipWriter.Flush()
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
		}
	} else if flusher, ok := w.(http.Flusher); ok {
		flush = flusher.Flush
	}

	w.WriteHeader(http.StatusOK)

	src := newDemuxReader(logsReader, info.Config != nil && info.Config.Tty)
	if err := writeContainerLogsText(out, src, opts, flush); err != nil {
		log.Debug().Err(err).Str("container", info.ID).Msg("container logs text export stopped")
		return nil
	}

	if err := closeOut(); err != nil {
		log.Debug().Err(err).Str("container", info.ID).Msg("container logs text export close failed")
	}

	return nil
}

// containerLogsTextFilename builds an ASCII download name from the container
// name and the export time.
func containerLogsTextFilename(name string, now time.Time) string {
	var b strings.Builder
	for _, r := range strings.TrimPrefix(name, "/") {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		b.WriteString("container")
	}

	return b.String() + "-" + now.UTC().Format("20060102-150405") + ".log"
}

// demuxReader removes the 8-byte stream headers of the Docker multiplexed
// log format and returns the payload bytes in order. TTY containers log raw
// text, which is passed through unchanged.
type demuxReader struct {
	src       io.Reader
	tty       bool
	header    [8]byte
	remaining int
}

func newDemuxReader(src io.Reader, tty bool) *demuxReader {
	return &demuxReader{src: src, tty: tty}
}

func (d *demuxReader) Read(p []byte) (int, error) {
	if d.tty {
		return d.src.Read(p)
	}

	for {
		if d.remaining > 0 {
			if len(p) > d.remaining {
				p = p[:d.remaining]
			}
			n, err := d.src.Read(p)
			d.remaining -= n
			return n, err
		}

		if _, err := io.ReadFull(d.src, d.header[:]); err != nil {
			return 0, err
		}
		d.remaining = int(binary.BigEndian.Uint32(d.header[4:8]))
	}
}

// textLineFilter decides which lines of the export are written: every line,
// or the lines matching the pattern with their context.
type textLineFilter struct {
	pattern *regexp.Regexp
	context int
	before  []string
	after   int
}

func (f *textLineFilter) match(line string) []string {
	if f.pattern == nil {
		return []string{line}
	}

	if f.pattern.MatchString(line) {
		written := make([]string, 0, len(f.before)+1)
		written = append(written, f.before...)
		written = append(written, line)
		f.before = f.before[:0]
		f.after = f.context
		return written
	}

	if f.after > 0 {
		f.after--
		return []string{line}
	}

	if f.context > 0 {
		if len(f.before) == f.context {
			copy(f.before, f.before[1:])
			f.before[len(f.before)-1] = line
		} else {
			f.before = append(f.before, line)
		}
	}

	return nil
}

// writeContainerLogsText copies the demuxed log stream to out line by line,
// applying the grep filter and the line cap, and flushes periodically.
func writeContainerLogsText(out io.Writer, src io.Reader, opts *containerLogsTextOptions, flush func()) error {
	buffered := bufio.NewWriterSize(out, 64<<10)
	filter := &textLineFilter{pattern: opts.pattern, context: opts.context}
	reader := bufio.NewReaderSize(src, containerLogsTextMaxLineLength)

	written, unflushed := 0, 0
	for {
		line, _, err := reader.ReadLine()
		if len(line) > 0 {
			for _, text := range filter.match(strings.ToValidUTF8(string(line), "\uFFFD")) {
				if _, werr := buffered.WriteString(text); werr != nil {
					return werr
				}
				if _, werr := buffered.WriteString("\n"); werr != nil {
					return werr
				}
				written++
				unflushed += len(text) + 1
			}
		}

		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return buffered.Flush()
			}
			return err
		}

		if opts.maxLines > 0 && written >= opts.maxLines {
			return buffered.Flush()
		}

		if unflushed >= containerLogsTextFlushInterval {
			unflushed = 0
			if err := buffered.Flush(); err != nil {
				return err
			}
			if flush != nil {
				flush()
			}
		}
	}
}
