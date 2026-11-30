// Package whatnot is a client for the Whatnot Seller API (REST v2):
// products, variants, inventory and merchandising, authenticated with a personal
// access token.
//
// Reference: https://developers.whatnot.com/whatnot-seller-api
package whatnot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is the production Seller API. Whatnot documents no sandbox.
const DefaultBaseURL = "https://api.whatnot.com/seller-api/rest/v2"

const (
	maxPageLimit    = 50       // the API's cap on `limit`
	maxErrorBody    = 4 << 10  // bytes of an error body kept on an APIError
	maxResponseBody = 10 << 20 // bytes of a success body the client will decode
	defaultTimeout  = 30 * time.Second
)

// Client calls the Whatnot Seller API. It is safe for concurrent use.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// New builds a client for baseURL (normally DefaultBaseURL) authenticated with
// a personal access token (`wn_pat_tk_...`). A nil httpClient gets a default
// one with a 30s timeout.
//
// The base URL must be HTTPS, so the token is never sent in clear text; plain
// HTTP is accepted only for a loopback host, which is what tests use. For the
// same reason the client never follows a redirect, whatever httpClient is
// passed (it is copied, not modified): Go resends Authorization to the same
// host over plain HTTP, and replays a redirected POST as a bodyless GET. A 3xx
// comes back as an *APIError.
func New(baseURL, token string, httpClient *http.Client) (*Client, error) {
	if token == "" {
		return nil, errors.New("whatnot: access token is required")
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("whatnot: invalid base URL: %w", err)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("whatnot: base URL %q has no host", baseURL)
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && isLoopback(u.Hostname())) {
		return nil, fmt.Errorf("whatnot: base URL %q must use https", baseURL)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("whatnot: base URL %q must not carry a query or fragment", baseURL)
	}
	hc := http.Client{Timeout: defaultTimeout}
	if httpClient != nil {
		hc = *httpClient
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), token: token, http: &hc}, nil
}

func isLoopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

// APIError is any non-2xx answer from Whatnot. Use errors.As to read the
// status: 401 bad token, 403 seller not approved or feature not enabled, 404
// not found, 409 not allowed in the current state, 422 validation.
type APIError struct {
	StatusCode int
	Method     string
	Path       string
	// Body is the response body, truncated. Whatnot documents no single error
	// envelope, so it is left undecoded.
	Body string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("whatnot: %s %s: status %d: %s", e.Method, e.Path, e.StatusCode, e.Body)
}

// ListParams pages a list endpoint. The zero value asks for the first page at
// the API's defaults (10 results, newest first).
type ListParams struct {
	// Limit is the page size, 1-50. Zero leaves it to the API (10).
	Limit int
	// Cursor is the NextCursor of the previous page; empty for the first.
	Cursor string
	// Ascending flips the order to oldest first.
	Ascending bool
}

func (p ListParams) query() (url.Values, error) {
	if p.Limit < 0 || p.Limit > maxPageLimit {
		return nil, fmt.Errorf("whatnot: limit must be between 1 and %d, got %d", maxPageLimit, p.Limit)
	}
	q := url.Values{}
	if p.Limit > 0 {
		q.Set("limit", strconv.Itoa(p.Limit))
	}
	if p.Cursor != "" {
		q.Set("cursor", p.Cursor)
	}
	if p.Ascending {
		q.Set("reverse", "false")
	}
	return q, nil
}

// Page is one page of a list. An empty NextCursor means there are no more.
type Page[T any] struct {
	Data       []T    `json:"data"`
	NextCursor string `json:"next_cursor"`
}

// pathID escapes an id for use as one path segment. Empty and dot segments
// are refused: they would address a different endpoint than the caller meant.
func pathID(name, id string) (string, error) {
	if id == "" || id == "." || id == ".." {
		return "", fmt.Errorf("whatnot: invalid %s %q", name, id)
	}
	return url.PathEscape(id), nil
}

// do sends one request. in is JSON-encoded as the body when non-nil; out is
// JSON-decoded from a 2xx answer when non-nil.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("whatnot: encode %s %s: %w", method, path, err)
		}
		body = bytes.NewReader(b)
	}

	target := c.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return fmt.Errorf("whatnot: build %s %s: %w", method, path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("whatnot: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// A read error only shortens the diagnostic; the status is the answer.
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return &APIError{StatusCode: resp.StatusCode, Method: method, Path: path, Body: string(b)}
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBody)).Decode(out); err != nil {
		return fmt.Errorf("whatnot: decode %s %s: %w", method, path, err)
	}
	return nil
}
