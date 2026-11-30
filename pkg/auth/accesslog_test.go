package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/infrapi/kut/pkg/config"
	"github.com/infrapi/kut/pkg/server"
)

// accessLog serves one request on a real engine logging in JSON, through
// mw, and returns its access log line.
func accessLog(t *testing.T, mw gin.HandlerFunc, method, path string) map[string]any {
	t.Helper()
	var out bytes.Buffer
	previous := gin.DefaultWriter
	gin.DefaultWriter = &out
	t.Cleanup(func() { gin.DefaultWriter = previous })

	// the service's config, as it loads it, logging in JSON
	f, err := os.CreateTemp(t.TempDir(), "*.env")
	require.NoError(t, err)
	_, err = f.WriteString("INFRAPI_APP_NAME=compute\nINFRAPI_APP_PLATFORM=sandbox\nINFRAPI_APP_REGION=eu-west-1\n" +
		"INFRAPI_APP_LOCATION=dc1\nINFRAPI_APP_FQDN=compute.example.com\nINFRAPI_APP_URL=http://compute.example.com\n" +
		"INFRAPI_APP_LOG_FORMAT=json\n")
	require.NoError(t, err)
	require.NoError(t, f.Close())
	t.Setenv("INFRAPI_CONFIG_DOTENV_FILE", f.Name())
	vars, err := config.NewConfig()
	require.NoError(t, err)
	cfg, err := vars.GetAppConfig()
	require.NoError(t, err)

	app, err := server.NewServerGin(cfg, []string{"/apis/compute.infrapi.io/v1"})
	require.NoError(t, err)
	app.Any("/apis/compute.infrapi.io/v1/namespaces/:namespace/*resource", mw, func(c *gin.Context) { c.Status(http.StatusOK) })

	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("Authorization", "Bearer good-token")
	app.ServeHTTP(httptest.NewRecorder(), req)

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	var line map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[len(lines)-1]), &line), out.String())
	return line
}

// The access log line names the caller Middleware verified.
func TestMiddleware_logsUser(t *testing.T) {
	authSvc := authStub(t, "good-token", `{"sub":"jdoe@example.com","provider":"okta","authorization":"idm"}`)
	defer authSvc.Close()
	client, err := NewClient(ClientOptions{BaseURL: authSvc.URL})
	require.NoError(t, err)

	line := accessLog(t, client.Middleware(), http.MethodGet, "/apis/compute.infrapi.io/v1/namespaces/acme/vms")
	assert.EqualValues(t, 200, line["status"])
	assert.Equal(t, "jdoe@example.com", line["user"])
}

// It names the caller RequireAccess checked, refused ones too.
func TestRequireAccess_logsUser(t *testing.T) {
	for name, c := range map[string]struct {
		decision string
		status   float64
	}{
		"allowed": {`{"allowed":true,"user":"jdoe@example.com"}`, 200},
		"denied":  {`{"allowed":false,"reason":"nope","user":"jdoe@example.com"}`, 403},
	} {
		t.Run(name, func(t *testing.T) {
			authSvc := authorizeStub(t, "good-token", c.decision)
			defer authSvc.Close()
			client, err := NewClient(ClientOptions{BaseURL: authSvc.URL})
			require.NoError(t, err)

			line := accessLog(t, client.RequireAccess(), http.MethodDelete, "/apis/compute.infrapi.io/v1/namespaces/acme/vms/web-1")
			assert.Equal(t, c.status, line["status"])
			assert.Equal(t, "jdoe@example.com", line["user"])
		})
	}
}
