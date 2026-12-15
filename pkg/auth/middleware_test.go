package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/infrapi/kut/pkg/api"
	"github.com/infrapi/kut/pkg/server"
)

func init() { gin.SetMode(gin.TestMode) }

func testEngine(t *testing.T, client *Client) *gin.Engine {
	t.Helper()
	app := gin.New()
	app.GET("/widgets", client.Middleware(), func(c *gin.Context) {
		user, ok := GetUser(c)
		require.True(t, ok)
		c.JSON(http.StatusOK, gin.H{"sub": user.Subject})
	})
	return app
}

func TestMiddleware_authenticates(t *testing.T) {
	authSvc := authStub(t, "good-token", `{"sub":"jdoe","provider":"okta","authorization":"idm"}`)
	defer authSvc.Close()

	client, err := NewClient(ClientOptions{BaseURL: authSvc.URL})
	require.NoError(t, err)

	app := testEngine(t, client)

	req := httptest.NewRequest(http.MethodGet, "/widgets", nil)
	req.Header.Set("Authorization", "Bearer good-token")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"sub":"jdoe"}`, w.Body.String())
}

func TestMiddleware_missingHeader(t *testing.T) {
	authSvc := authStub(t, "good-token", `{}`)
	defer authSvc.Close()

	client, err := NewClient(ClientOptions{BaseURL: authSvc.URL})
	require.NoError(t, err)

	app := testEngine(t, client)

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/widgets", nil))

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestMiddleware_tokenRejected(t *testing.T) {
	authSvc := authStub(t, "good-token", `{}`)
	defer authSvc.Close()

	client, err := NewClient(ClientOptions{BaseURL: authSvc.URL})
	require.NoError(t, err)

	app := testEngine(t, client)

	req := httptest.NewRequest(http.MethodGet, "/widgets", nil)
	req.Header.Set("Authorization", "Bearer bad-token")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestGetUser_notSet(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	_, ok := GetUser(c)
	assert.False(t, ok)
}

func testAccessEngine(t *testing.T, client *Client) *gin.Engine {
	t.Helper()
	app := gin.New()
	app.Any("/apis/:api/v1/namespaces/:namespace/*resource", client.RequireAccess(), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	return app
}

func TestRequireAccess_allowed(t *testing.T) {
	authSvc := authorizeStub(t, "good-token", `{"allowed":true}`)
	defer authSvc.Close()

	client, err := NewClient(ClientOptions{BaseURL: authSvc.URL})
	require.NoError(t, err)

	app := testAccessEngine(t, client)

	req := httptest.NewRequest(http.MethodGet, "/apis/compute.infrapi.io/v1/namespaces/core/vm", nil)
	req.Header.Set("Authorization", "Bearer good-token")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestRequireAccess_denied(t *testing.T) {
	authSvc := authorizeStub(t, "good-token", `{"allowed":false,"reason":"nope"}`)
	defer authSvc.Close()

	client, err := NewClient(ClientOptions{BaseURL: authSvc.URL})
	require.NoError(t, err)

	app := testAccessEngine(t, client)

	req := httptest.NewRequest(http.MethodDelete, "/apis/compute.infrapi.io/v1/namespaces/core/vm/123", nil)
	req.Header.Set("Authorization", "Bearer good-token")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestRequireAccess_missingHeader(t *testing.T) {
	authSvc := authorizeStub(t, "good-token", `{"allowed":true}`)
	defer authSvc.Close()

	client, err := NewClient(ClientOptions{BaseURL: authSvc.URL})
	require.NoError(t, err)

	app := testAccessEngine(t, client)

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/apis/compute.infrapi.io/v1/namespaces/core/vm", nil))

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

// TestRequireAccess_apiGroup checks RequireAccess on routes mounted by
// server.APIGroup, with named parameters rather than a wildcard, and what it
// asks the authorization service.
func TestRequireAccess_apiGroup(t *testing.T) {
	var got AuthorizeRequest
	authSvc := httptest.NewServer(withDiscovery(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		_, _ = w.Write([]byte(`{"allowed":true,"user":"jdoe"}`))
	})))
	defer authSvc.Close()

	client, err := NewClient(ClientOptions{BaseURL: authSvc.URL})
	require.NoError(t, err)

	app := gin.New()
	vms, err := server.APIGroup(app, api.Group{Name: "compute.infrapi.io", Version: "v2beta1"})
	require.NoError(t, err)
	vms.Use(client.RequireAccess())
	var user string
	vms.POST("/vm/:id/reboot", func(c *gin.Context) { user = CheckedUser(c); c.Status(http.StatusAccepted) })

	req := httptest.NewRequest(http.MethodPost, "/apis/compute.infrapi.io/v2beta1/namespaces/core/vm/123/reboot", nil)
	req.Header.Set("Authorization", "Bearer good-token")
	req.Header.Set("X-Request-Id", "req-1")
	req.Header.Set("User-Agent", "curl/8")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	assert.Equal(t, http.StatusAccepted, w.Code)
	// the request's context, as the service received it: Kayra's audit's
	assert.Equal(t, AuthorizeRequest{
		Namespace: "core", Api: "compute.infrapi.io", Resource: "vm/reboot", Verb: "create",
		Name: "123", RequestID: "req-1", SourceIP: "192.0.2.1", UserAgent: "curl/8",
	}, got)
	assert.Equal(t, "jdoe", user, "the check's user, kept in the context")
}

// A cluster-scoped path asks for no namespace.
func TestRequireAccess_cluster(t *testing.T) {
	var got AuthorizeRequest
	authSvc := httptest.NewServer(withDiscovery(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		_, _ = w.Write([]byte(`{"allowed":true}`))
	})))
	defer authSvc.Close()
	client, err := NewClient(ClientOptions{BaseURL: authSvc.URL})
	require.NoError(t, err)

	app := gin.New()
	app.PUT("/apis/compute.infrapi.io/v1/hosts/:host/status", client.RequireAccess(), func(c *gin.Context) { c.Status(http.StatusOK) })
	req := httptest.NewRequest(http.MethodPut, "/apis/compute.infrapi.io/v1/hosts/host01/status", nil)
	req.Header.Set("Authorization", "Bearer good-token")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, AuthorizeRequest{Api: "compute.infrapi.io", Resource: "hosts/status", Verb: "update", Name: "host01", SourceIP: "192.0.2.1"}, got)
}

func TestRequireAccess_outsideLayout(t *testing.T) {
	authSvc := authorizeStub(t, "good-token", `{"allowed":true}`)
	defer authSvc.Close()

	client, err := NewClient(ClientOptions{BaseURL: authSvc.URL})
	require.NoError(t, err)

	app := gin.New()
	app.GET("/widgets", client.RequireAccess(), func(c *gin.Context) { c.Status(http.StatusOK) })

	req := httptest.NewRequest(http.MethodGet, "/widgets", nil)
	req.Header.Set("Authorization", "Bearer good-token")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
}

// An id holding a "/" is sent escaped, %2F: RequireAccess reads the escaped
// path, so the RBAC is asked about the route's resource and the whole id,
// never about a part of the id taken for an action.
func TestRequireAccess_escapedID(t *testing.T) {
	var got []AuthorizeRequest
	authSvc := httptest.NewServer(withDiscovery(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q AuthorizeRequest
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&q))
		got = append(got, q)
		_, err := w.Write([]byte(`{"allowed":true}`))
		assert.NoError(t, err)
	})))
	defer authSvc.Close()
	client, err := NewClient(ClientOptions{BaseURL: authSvc.URL})
	require.NoError(t, err)

	app := gin.New()
	app.UseRawPath = true // as server.NewServerGin does
	vms, err := server.APIGroup(app, api.Group{Name: "compute.infrapi.io", Version: "v1"})
	require.NoError(t, err)
	vms.Use(client.RequireAccess())
	var ids []string
	handler := func(c *gin.Context) { ids = append(ids, c.Param("id")); c.Status(http.StatusNoContent) }
	vms.DELETE("/vms/:id", handler)
	vms.POST("/vms/:id/reboot", handler)

	for _, c := range []struct{ method, path string }{
		{http.MethodDelete, "/apis/compute.infrapi.io/v1/namespaces/core/vms/eu-west%2Freboot"},
		{http.MethodPost, "/apis/compute.infrapi.io/v1/namespaces/core/vms/eu-west%2Fweb-1/reboot"},
	} {
		req := httptest.NewRequest(c.method, c.path, nil)
		req.Header.Set("Authorization", "Bearer good-token")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		require.Equal(t, http.StatusNoContent, w.Code, c.path)
	}
	assert.Equal(t, []string{"eu-west/reboot", "eu-west/web-1"}, ids, "the handlers get the ids unescaped")
	require.Len(t, got, 2)
	assert.Equal(t, "vms", got[0].Resource, "a delete of a vm, not of its action reboot")
	assert.Equal(t, "delete", got[0].Verb)
	assert.Equal(t, "eu-west/reboot", got[0].Name)
	assert.Equal(t, "vms/reboot", got[1].Resource)
	assert.Equal(t, "create", got[1].Verb)
	assert.Equal(t, "eu-west/web-1", got[1].Name)
}

func TestObjectName(t *testing.T) {
	for resource, want := range map[string]string{
		"vms":                      "",
		"vms/web-1":                "web-1",
		"vms/web-1/reboot":         "web-1",
		"vms/eu-west%2Fweb-1":      "eu-west/web-1",
		"vms/web-1/disks/eu%2Fd-1": "eu/d-1",
	} {
		got, err := ObjectName(resource)
		require.NoError(t, err, resource)
		assert.Equal(t, want, got, resource)
	}
	_, err := ObjectName("vms/%zz")
	assert.Error(t, err)
}
