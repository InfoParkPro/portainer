package endpoints

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	portainer "github.com/portainer/portainer/api"
	"github.com/portainer/portainer/api/apikey"
	"github.com/portainer/portainer/api/datastore"
	dockerclient "github.com/portainer/portainer/api/docker/client"
	"github.com/portainer/portainer/api/http/security"
	"github.com/portainer/portainer/api/internal/testhelpers"
	"github.com/portainer/portainer/api/jwt"

	"github.com/docker/docker/api/types/container"
	"github.com/segmentio/encoding/json"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	logsTextEndpointID  portainer.EndpointID = 1
	logsTextAdminUserID portainer.UserID     = 1
	logsTextStdUserID   portainer.UserID     = 2

	logsTextTimestamp = "2026-12-13T01:02:03.000000000Z "
)

// dockerLogFrame builds one frame of the Docker multiplexed log stream:
// stream type, three zero bytes, big endian payload length, payload.
func dockerLogFrame(stream byte, payload string) []byte {
	frame := make([]byte, 8+len(payload))
	frame[0] = stream
	binary.BigEndian.PutUint32(frame[4:8], uint32(len(payload)))
	copy(frame[8:], payload)
	return frame
}

func logsTextInspect(id, name string, tty bool, labels map[string]string) container.InspectResponse {
	return container.InspectResponse{
		ContainerJSONBase: &container.ContainerJSONBase{ID: id, Name: name},
		Config:            &container.Config{Tty: tty, Labels: labels},
	}
}

// newLogsTextMockServer mimics the Docker API for the logs export. It serves
// four log lines, split over frames the way Docker does it: a frame may end
// in the middle of a line and a line may be split over two frames.
func newLogsTextMockServer(t *testing.T) string {
	t.Helper()

	containers := map[string]container.InspectResponse{
		"web":    logsTextInspect("c1", "/web", false, nil),
		"raw":    logsTextInspect("c2", "/raw tty", true, nil),
		"lock":   logsTextInspect("c3", "/lock", false, map[string]string{"com.docker.compose.project": "secret"}),
		"shared": logsTextInspect("c4", "/shared", false, nil),
	}

	lines := []string{
		"info: started\n",
		"error: boom\n",
		"warn: flapping\n",
		"error: again\n",
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		urlPath := r.URL.Path

		switch {
		case urlPath == "/_ping":
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("API-Version", "1.51")
			w.WriteHeader(http.StatusOK)

		case strings.HasSuffix(urlPath, "/json") && strings.Contains(urlPath, "/containers/"):
			ref := urlPath[:len(urlPath)-len("/json")]
			ref = ref[strings.LastIndex(ref, "/")+1:]
			info, ok := containers[ref]
			if !ok {
				// Docker resolves container ids as well as names
				for _, candidate := range containers {
					if candidate.ID == ref {
						info, ok = candidate, true
						break
					}
				}
			}
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]string{"message": "no such container"})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(info)

		case strings.HasSuffix(urlPath, "/logs") && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "application/vnd.docker.multiplexed-stream")
			ref := urlPath[:len(urlPath)-len("/logs")]
			ref = ref[strings.LastIndex(ref, "/")+1:]
			tty := ref == "c2"
			timestamps := r.URL.Query().Get("timestamps") == "1" || r.URL.Query().Get("timestamps") == "true"

			// a single stdout frame holding the first line and the start of the
			// second one, then a stderr frame with the rest, like a real stream
			texts := append([]string{}, lines...)
			if timestamps {
				for i := range texts {
					texts[i] = logsTextTimestamp + texts[i]
				}
			}

			// the second line is split between two frames after its "error: " prefix
			split := len("error: ")
			if timestamps {
				split += len(logsTextTimestamp)
			}
			chunks := []struct {
				stream byte
				text   string
			}{
				{1, texts[0] + texts[1][:split]},
				{2, texts[1][split:] + texts[2]},
				{1, texts[3]},
			}
			for _, chunk := range chunks {
				text := chunk.text
				if tty {
					_, _ = w.Write([]byte(text))
					continue
				}
				_, _ = w.Write(dockerLogFrame(chunk.stream, text))
			}

		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	t.Cleanup(srv.Close)

	return "tcp://" + strings.TrimPrefix(srv.URL, "http://")
}

func newLogsTextHandler(t *testing.T, bouncer security.BouncerService) *Handler {
	t.Helper()

	handler := NewHandler(bouncer)
	handler.DockerClientFactory = dockerclient.NewClientFactory(nil, nil)
	return handler
}

func logsTextRequest(t *testing.T, jwtService *jwt.Service, store *datastore.Store, userID portainer.UserID, target string, header map[string]string) (*http.Request, *httptest.ResponseRecorder) {
	t.Helper()

	req := httptest.NewRequest(http.MethodGet, "/endpoints/"+strconv.Itoa(int(logsTextEndpointID))+"/containers/"+target, nil)
	user, err := store.User().Read(userID)
	require.NoError(t, err)
	token, _, err := jwtService.GenerateToken(&portainer.TokenData{ID: user.ID, Username: user.Username, Role: user.Role})
	require.NoError(t, err)
	testhelpers.AddTestSecurityCookie(req, token)
	for name, value := range header {
		req.Header.Set(name, value)
	}

	return req, httptest.NewRecorder()
}

func TestEndpointContainerLogsText(t *testing.T) {
	_, store := datastore.MustNewTestStore(t, true, true)

	require.NoError(t, store.User().Create(&portainer.User{ID: logsTextAdminUserID, Username: "admin", Role: portainer.AdministratorRole}))
	require.NoError(t, store.User().Create(&portainer.User{ID: logsTextStdUserID, Username: "standard", Role: portainer.StandardUserRole}))

	dockerURL := newLogsTextMockServer(t)
	require.NoError(t, store.Endpoint().Create(&portainer.Endpoint{
		ID: logsTextEndpointID, Name: "docker", GroupID: 1, Type: portainer.DockerEnvironment, URL: dockerURL,
		UserAccessPolicies: portainer.UserAccessPolicies{logsTextStdUserID: {}},
	}))
	require.NoError(t, store.ResourceControl().Create(&portainer.ResourceControl{
		ResourceID:         "c3",
		Type:               portainer.ContainerResourceControl,
		AdministratorsOnly: true,
	}))
	require.NoError(t, store.ResourceControl().Create(&portainer.ResourceControl{
		ResourceID:   "c4",
		Type:         portainer.ContainerResourceControl,
		UserAccesses: []portainer.UserResourceAccess{{UserID: logsTextStdUserID, AccessLevel: portainer.ReadWriteAccessLevel}},
	}))

	jwtService, err := jwt.NewService("1h", store)
	require.NoError(t, err)
	bouncer := security.NewRequestBouncer(t.Context(), store, jwtService, apikey.NewAPIKeyService(store.APIKeyRepository(), store.User()))
	handler := newLogsTextHandler(t, bouncer)
	handler.DataStore = store

	allLines := "info: started\nerror: boom\nwarn: flapping\nerror: again\n"
	timestampedLines := strings.Join([]string{
		logsTextTimestamp + "info: started\n",
		logsTextTimestamp + "error: boom\n",
		logsTextTimestamp + "warn: flapping\n",
		logsTextTimestamp + "error: again\n",
	}, "")

	tests := []struct {
		name           string
		userID         portainer.UserID
		target         string
		query          string
		header         map[string]string
		expectedStatus int
		expectedBody   string
		expectedHeader map[string]string
	}{
		{
			name:           "admin exports every line with timestamps",
			userID:         logsTextAdminUserID,
			target:         "web",
			expectedStatus: http.StatusOK,
			expectedBody:   timestampedLines,
			expectedHeader: map[string]string{"Content-Type": "text/plain; charset=utf-8"},
		},
		{
			name:           "timestamps can be disabled",
			userID:         logsTextAdminUserID,
			target:         "web",
			query:          "timestamps=0",
			expectedStatus: http.StatusOK,
			expectedBody:   allLines,
		},
		{
			name:           "grep keeps matching lines only",
			userID:         logsTextAdminUserID,
			target:         "web",
			query:          "timestamps=0&grep=error",
			expectedStatus: http.StatusOK,
			expectedBody:   "error: boom\nerror: again\n",
		},
		{
			name:           "grep with context keeps the neighbours of a match",
			userID:         logsTextAdminUserID,
			target:         "web",
			query:          "timestamps=0&grep=boom&context=1",
			expectedStatus: http.StatusOK,
			expectedBody:   "info: started\nerror: boom\nwarn: flapping\n",
		},
		{
			name:           "grep is case sensitive unless ignoreCase is set",
			userID:         logsTextAdminUserID,
			target:         "web",
			query:          "timestamps=0&grep=ERROR&ignoreCase=1",
			expectedStatus: http.StatusOK,
			expectedBody:   "error: boom\nerror: again\n",
		},
		{
			name:           "grep applies to the timestamp prefix",
			userID:         logsTextAdminUserID,
			target:         "web",
			query:          "grep=01%3A02%3A03",
			expectedStatus: http.StatusOK,
			expectedBody:   timestampedLines,
		},
		{
			name:           "maxLines caps the export",
			userID:         logsTextAdminUserID,
			target:         "web",
			query:          "timestamps=0&maxLines=2",
			expectedStatus: http.StatusOK,
			expectedBody:   "info: started\nerror: boom\n",
		},
		{
			name:           "tty containers are passed through",
			userID:         logsTextAdminUserID,
			target:         "raw",
			query:          "timestamps=0",
			expectedStatus: http.StatusOK,
			expectedBody:   allLines,
		},
		{
			name:           "download name comes from the container name",
			userID:         logsTextAdminUserID,
			target:         "raw",
			query:          "timestamps=0",
			expectedStatus: http.StatusOK,
			expectedBody:   allLines,
			expectedHeader: map[string]string{"Content-Disposition": `attachment; filename="raw_tty-`},
		},
		{
			name:           "gzip is used when accepted",
			userID:         logsTextAdminUserID,
			target:         "web",
			query:          "timestamps=0",
			header:         map[string]string{"Accept-Encoding": "gzip, deflate"},
			expectedStatus: http.StatusOK,
			expectedBody:   allLines,
			expectedHeader: map[string]string{"Content-Encoding": "gzip"},
		},
		{
			name:           "both streams disabled is a bad request",
			userID:         logsTextAdminUserID,
			target:         "web",
			query:          "stdout=0&stderr=0",
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "invalid grep is a bad request",
			userID:         logsTextAdminUserID,
			target:         "web",
			query:          "grep=%5B",
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "invalid since is a bad request",
			userID:         logsTextAdminUserID,
			target:         "web",
			query:          "since=yesterday",
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "unknown container is not found",
			userID:         logsTextAdminUserID,
			target:         "missing",
			expectedStatus: http.StatusNotFound,
		},
		{
			name:           "standard user exports a container she has access to",
			userID:         logsTextStdUserID,
			target:         "shared",
			query:          "timestamps=0",
			expectedStatus: http.StatusOK,
			expectedBody:   allLines,
		},
		{
			name:           "standard user on a container without resource control gets not found",
			userID:         logsTextStdUserID,
			target:         "web",
			query:          "timestamps=0",
			expectedStatus: http.StatusNotFound,
		},
		{
			name:           "standard user on administrators only container gets not found",
			userID:         logsTextStdUserID,
			target:         "lock",
			expectedStatus: http.StatusNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := tt.target + "/logs/text"
			if tt.query != "" {
				target += "?" + tt.query
			}
			req, rr := logsTextRequest(t, jwtService, store, tt.userID, target, tt.header)
			handler.ServeHTTP(rr, req)

			assert.Equal(t, tt.expectedStatus, rr.Code, rr.Body.String())
			for name, value := range tt.expectedHeader {
				assert.Contains(t, rr.Header().Get(name), value)
			}
			if tt.expectedStatus != http.StatusOK {
				return
			}

			body := rr.Body.Bytes()
			if rr.Header().Get("Content-Encoding") == "gzip" {
				reader, err := gzip.NewReader(bytes.NewReader(body))
				require.NoError(t, err)
				body, err = io.ReadAll(reader)
				require.NoError(t, err)
			}
			assert.Equal(t, tt.expectedBody, string(body))
		})
	}
}

func TestContainerLogsTextFilename(t *testing.T) {
	now := time.Date(2026, 12, 13, 1, 2, 3, 0, time.UTC)

	assert.Equal(t, "web_1-20261213-010203.log", containerLogsTextFilename("/web_1", now))
	assert.Equal(t, "my_app__x-20261213-010203.log", containerLogsTextFilename("/my app /x", now))
	assert.Equal(t, "container-20261213-010203.log", containerLogsTextFilename("/", now))
}

func TestDemuxReader(t *testing.T) {
	stream := bytes.NewReader(bytes.Join([][]byte{
		dockerLogFrame(1, "first\nsec"),
		dockerLogFrame(2, "ond\nthird\n"),
		dockerLogFrame(1, ""),
	}, nil))

	out, err := io.ReadAll(newDemuxReader(stream, false))
	require.NoError(t, err)
	assert.Equal(t, "first\nsecond\nthird\n", string(out))

	raw := bytes.NewReader([]byte("plain\ntext\n"))
	out, err = io.ReadAll(newDemuxReader(raw, true))
	require.NoError(t, err)
	assert.Equal(t, "plain\ntext\n", string(out))
}

func TestTextLineFilter(t *testing.T) {
	pattern, err := regexp.Compile("err")
	require.NoError(t, err)

	filter := &textLineFilter{pattern: pattern, context: 2}
	var written []string
	for _, line := range []string{"a", "b", "c", "err1", "d", "e", "f", "err2", "g"} {
		written = append(written, filter.match(line)...)
	}

	assert.Equal(t, []string{"b", "c", "err1", "d", "e", "f", "err2", "g"}, written)

	everything := &textLineFilter{}
	assert.Equal(t, []string{"x"}, everything.match("x"))
}

func TestWriteContainerLogsTextSplitsVeryLongLines(t *testing.T) {
	opts, err := parseContainerLogsTextOptions(httptest.NewRequest(http.MethodGet, "/", nil))
	require.NoError(t, err)

	long := strings.Repeat("x", containerLogsTextMaxLineLength+10) + "\nshort\n"
	var out bytes.Buffer
	require.NoError(t, writeContainerLogsText(&out, strings.NewReader(long), opts, nil))

	assert.Equal(t, strings.Repeat("x", containerLogsTextMaxLineLength)+"\n"+strings.Repeat("x", 10)+"\nshort\n", out.String())
}
