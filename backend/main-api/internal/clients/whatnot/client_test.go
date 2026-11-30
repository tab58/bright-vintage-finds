package whatnot

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testToken = "wn_pat_tk_secret"

// recorded is what the fake Whatnot server saw.
type recorded struct {
	calls       int
	method      string
	path        string
	query       string
	auth        string
	contentType string
	body        string
}

// newTestClient returns a client pointed at a local server that answers every
// request with the given status and body, and records what it received.
func newTestClient(t *testing.T, status int, respBody string) (*Client, *recorded) {
	t.Helper()
	rec := &recorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		rec.calls++
		rec.method = r.Method
		rec.path = r.URL.EscapedPath()
		rec.query = r.URL.RawQuery
		rec.auth = r.Header.Get("Authorization")
		rec.contentType = r.Header.Get("Content-Type")
		rec.body = string(b)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, respBody)
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL+"/seller-api/rest/v2/", testToken, nil)
	require.NoError(t, err)
	return c, rec
}

func TestNew(t *testing.T) {
	tests := []struct {
		name    string
		baseURL string
		token   string
		wantErr bool
	}{
		{"production url", DefaultBaseURL, testToken, false},
		{"loopback http", "http://127.0.0.1:9999/v2", testToken, false},
		{"localhost http", "http://localhost:9999", testToken, false},
		{"empty token", DefaultBaseURL, "", true},
		{"plain http to a remote host", "http://api.whatnot.com/seller-api/rest/v2", testToken, true},
		{"no host", "/seller-api/rest/v2", testToken, true},
		{"not a url", "://nope", testToken, true},
		{"query in the base url", DefaultBaseURL + "?x=1", testToken, true},
		{"fragment in the base url", DefaultBaseURL + "#x", testToken, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := New(tt.baseURL, tt.token, nil)
			if tt.wantErr {
				require.Error(t, err)
				assert.Nil(t, c)
				return
			}
			require.NoError(t, err)
			assert.NotNil(t, c)
		})
	}
}

func TestRequestsCarryTheBearerToken(t *testing.T) {
	c, rec := newTestClient(t, http.StatusOK, `{"title":"x"}`)
	_, err := c.GetProduct(context.Background(), "1")
	require.NoError(t, err)
	assert.Equal(t, "Bearer "+testToken, rec.auth)
	assert.Empty(t, rec.contentType, "a bodyless request declares no content type")

	_, err = c.UpdateProduct(context.Background(), "1", UpdateProductRequest{})
	require.NoError(t, err)
	assert.Equal(t, "application/json", rec.contentType)
}

func TestEndpoints(t *testing.T) {
	ctx := context.Background()
	const prefix = "/seller-api/rest/v2"
	tests := []struct {
		name       string
		status     int
		resp       string
		call       func(c *Client) error
		wantMethod string
		wantPath   string
	}{
		{"create product", 201, `{"title":"x"}`, func(c *Client) error {
			_, err := c.CreateProduct(ctx, CreateProductRequest{Title: "x", Category: Category{ID: "7"}})
			return err
		}, "POST", "/products"},
		{"list products", 200, `{"data":[],"next_cursor":null}`, func(c *Client) error {
			_, err := c.ListProducts(ctx, ListParams{})
			return err
		}, "GET", "/products"},
		{"get product", 200, `{"title":"x"}`, func(c *Client) error {
			_, err := c.GetProduct(ctx, "12")
			return err
		}, "GET", "/products/12"},
		{"update product", 200, `{"title":"x"}`, func(c *Client) error {
			_, err := c.UpdateProduct(ctx, "12", UpdateProductRequest{})
			return err
		}, "PATCH", "/products/12"},
		{"delete product", 204, ``, func(c *Client) error {
			return c.DeleteProduct(ctx, "12")
		}, "DELETE", "/products/12"},
		{"set inventory", 207, `{"results":[]}`, func(c *Client) error {
			_, err := c.SetInventory(ctx, []SetInventoryItem{{VariantID: "v", Quantity: 1, IdempotencyKey: "k"}})
			return err
		}, "POST", "/inventory/set"},
		{"adjust inventory", 207, `{"results":[]}`, func(c *Client) error {
			_, err := c.AdjustInventory(ctx, []AdjustInventoryItem{{VariantID: "v", Delta: -1, IdempotencyKey: "k"}})
			return err
		}, "POST", "/inventory/adjust"},
		{"list variants", 200, `{"data":[],"next_cursor":null}`, func(c *Client) error {
			_, err := c.ListVariants(ctx, "12", ListParams{})
			return err
		}, "GET", "/products/12/variants"},
		{"get variant", 200, `{}`, func(c *Client) error {
			_, err := c.GetVariant(ctx, "12", "ab-cd")
			return err
		}, "GET", "/products/12/variants/ab-cd"},
		{"update variants", 207, `{"variants":[]}`, func(c *Client) error {
			_, err := c.UpdateVariants(ctx, "12", UpdateVariantsRequest{Variants: []VariantPatch{{ID: "ab-cd"}}})
			return err
		}, "PATCH", "/products/12/variants"},
		{"get merchandising", 200, `{}`, func(c *Client) error {
			_, err := c.GetMerchandising(ctx, "12")
			return err
		}, "GET", "/merchandising/products/12"},
		{"merchandise product", 200, `{}`, func(c *Client) error {
			_, err := c.MerchandiseProduct(ctx, "12", MerchandiseProductRequest{})
			return err
		}, "POST", "/merchandising/products/12"},
		{"list product shows", 200, `{"data":[],"next_cursor":null}`, func(c *Client) error {
			_, err := c.ListProductShows(ctx, "12", ListParams{})
			return err
		}, "GET", "/merchandising/products/12/shows"},
		{"id is path-escaped", 200, `{"title":"x"}`, func(c *Client) error {
			_, err := c.GetProduct(ctx, "a/b?c")
			return err
		}, "GET", "/products/a%2Fb%3Fc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, rec := newTestClient(t, tt.status, tt.resp)
			require.NoError(t, tt.call(c))
			assert.Equal(t, tt.wantMethod, rec.method)
			assert.Equal(t, prefix+tt.wantPath, rec.path)
		})
	}
}

func TestBadIDsAreRefusedBeforeAnyRequest(t *testing.T) {
	ctx := context.Background()
	for _, id := range []string{"", ".", ".."} {
		calls := map[string]func(c *Client) error{
			"get":       func(c *Client) error { _, err := c.GetProduct(ctx, id); return err },
			"update":    func(c *Client) error { _, err := c.UpdateProduct(ctx, id, UpdateProductRequest{}); return err },
			"delete":    func(c *Client) error { return c.DeleteProduct(ctx, id) },
			"get merch": func(c *Client) error { _, err := c.GetMerchandising(ctx, id); return err },
			"merchandise": func(c *Client) error {
				_, err := c.MerchandiseProduct(ctx, id, MerchandiseProductRequest{})
				return err
			},
			"shows":      func(c *Client) error { _, err := c.ListProductShows(ctx, id, ListParams{}); return err },
			"variants":   func(c *Client) error { _, err := c.ListVariants(ctx, id, ListParams{}); return err },
			"variant":    func(c *Client) error { _, err := c.GetVariant(ctx, id, "v"); return err },
			"variant id": func(c *Client) error { _, err := c.GetVariant(ctx, "12", id); return err },
			"update variants": func(c *Client) error {
				_, err := c.UpdateVariants(ctx, id, UpdateVariantsRequest{Variants: []VariantPatch{{ID: "v"}}})
				return err
			},
		}
		for name, call := range calls {
			t.Run(name+" "+id, func(t *testing.T) {
				c, rec := newTestClient(t, http.StatusOK, `{}`)
				require.Error(t, call(c))
				assert.Zero(t, rec.calls)
			})
		}
	}
}

func TestAPIError(t *testing.T) {
	for _, status := range []int{401, 403, 404, 409, 422, 500, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			c, _ := newTestClient(t, status, `{"detail":"nope"}`)
			_, err := c.GetProduct(context.Background(), "12")

			var apiErr *APIError
			require.True(t, errors.As(err, &apiErr))
			assert.Equal(t, status, apiErr.StatusCode)
			assert.Equal(t, `{"detail":"nope"}`, apiErr.Body)
			assert.Contains(t, err.Error(), "GET /products/12")
			assert.NotContains(t, err.Error(), testToken)
		})
	}

	t.Run("body is bounded", func(t *testing.T) {
		c, _ := newTestClient(t, 500, strings.Repeat("x", maxErrorBody*3))
		err := c.DeleteProduct(context.Background(), "12")
		var apiErr *APIError
		require.True(t, errors.As(err, &apiErr))
		assert.Len(t, apiErr.Body, maxErrorBody)
	})
}

func TestUndecodableSuccessBodyIsAnError(t *testing.T) {
	c, _ := newTestClient(t, http.StatusOK, `<html>gateway</html>`)
	_, err := c.GetProduct(context.Background(), "12")
	require.Error(t, err)
	var apiErr *APIError
	assert.False(t, errors.As(err, &apiErr))
}

func TestTransportFailureIsWrappedWithoutTheToken(t *testing.T) {
	c, err := New("http://127.0.0.1:1", testToken, nil)
	require.NoError(t, err)
	_, err = c.GetProduct(context.Background(), "12")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), testToken)
}

func TestRedirectsAreNeverFollowed(t *testing.T) {
	targetCalls := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetCalls++
		_, _ = io.WriteString(w, `{"title":"from the redirect target"}`)
	}))
	t.Cleanup(target.Close)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/elsewhere", http.StatusPermanentRedirect)
	}))
	t.Cleanup(origin.Close)

	callers := map[string]*http.Client{
		"default client":  nil,
		"caller's client": {},
	}
	for name, hc := range callers {
		t.Run(name, func(t *testing.T) {
			c, err := New(origin.URL, testToken, hc)
			require.NoError(t, err)

			_, err = c.CreateProduct(context.Background(), CreateProductRequest{Title: "x", Category: Category{ID: "7"}})
			var apiErr *APIError
			require.True(t, errors.As(err, &apiErr), "a 3xx is an error, not a decoded success")
			assert.Equal(t, http.StatusPermanentRedirect, apiErr.StatusCode)
			assert.Zero(t, targetCalls, "the token must not travel to the redirect target")
			if hc != nil {
				assert.Nil(t, hc.CheckRedirect, "the caller's client is copied, not modified")
			}
		})
	}
}

func TestListParams(t *testing.T) {
	tests := []struct {
		name      string
		params    ListParams
		wantQuery string
		wantErr   bool
	}{
		{"defaults send nothing", ListParams{}, "", false},
		{"limit", ListParams{Limit: 50}, "limit=50", false},
		{"cursor is escaped", ListParams{Cursor: "a b&c"}, "cursor=a+b%26c", false},
		{"ascending", ListParams{Ascending: true}, "reverse=false", false},
		{"all", ListParams{Limit: 1, Cursor: "c", Ascending: true}, "cursor=c&limit=1&reverse=false", false},
		{"limit over the cap", ListParams{Limit: 51}, "", true},
		{"negative limit", ListParams{Limit: -1}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, rec := newTestClient(t, http.StatusOK, `{"data":[],"next_cursor":null}`)
			_, err := c.ListProducts(context.Background(), tt.params)
			if tt.wantErr {
				require.Error(t, err)
				assert.Zero(t, rec.calls)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantQuery, rec.query)
		})
	}
}
