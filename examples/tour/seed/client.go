package seed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client is the api's caller: one HTTP Basic credential against its base URL.
type Client struct {
	Base, User, Password string
	HTTP                 *http.Client
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) (int, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Base, "/")+path, rd)
	if err != nil {
		return 0, err
	}
	req.SetBasicAuth(c.User, c.Password)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	h := c.HTTP
	if h == nil {
		h = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := h.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		return res.StatusCode, fmt.Errorf("%s %s: %d: %s", method, path, res.StatusCode, strings.TrimSpace(string(data)))
	}
	if raw, ok := out.(*string); ok {
		*raw = string(data)
		return res.StatusCode, nil
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return res.StatusCode, fmt.Errorf("%s %s: %w", method, path, err)
		}
	}
	return res.StatusCode, nil
}

// Namespace makes the namespace; one that exists is fine.
func (c *Client) Namespace(ctx context.Context, name string) error {
	_, err := c.do(ctx, "POST", "/api/namespaces", map[string]string{"name": name}, nil)
	return err
}

// Token mints an agent token bound to env, returning the raw secret.
func (c *Client) Token(ctx context.Context, namespace, env, label string) (string, error) {
	var out struct {
		Token string `json:"token"`
	}
	if _, err := c.do(ctx, "POST", "/api/tokens", map[string]string{"namespace": namespace, "env": env, "label": label}, &out); err != nil {
		return "", err
	}
	return out.Token, nil
}

// Tokens lists the labels of the live tokens.
func (c *Client) Tokens(ctx context.Context) ([]string, error) {
	var out []struct {
		Label  string `json:"label"`
		Status string `json:"status"`
	}
	if _, err := c.do(ctx, "GET", "/api/tokens", nil, &out); err != nil {
		return nil, err
	}
	var labels []string
	for _, t := range out {
		if t.Status == "active" {
			labels = append(labels, t.Label)
		}
	}
	return labels, nil
}

// Secret stores a secret value.
func (c *Client) Secret(ctx context.Context, name, value string) error {
	_, err := c.do(ctx, "PUT", "/api/secrets", map[string]string{"name": name, "value": value}, nil)
	return err
}

// WriteFile writes a path in the shell's filesystem.
func (c *Client) WriteFile(ctx context.Context, path, content string) error {
	_, err := c.do(ctx, "PUT", "/api/fs/write", map[string]string{"path": path, "content": content}, nil)
	return err
}

// ReadFile reads a path, "" and false when there is none.
func (c *Client) ReadFile(ctx context.Context, path string) (string, bool, error) {
	var content string
	code, err := c.do(ctx, "GET", "/api/fs/read?path="+url.QueryEscape(path), nil, &content)
	if code == http.StatusNotFound {
		return "", false, nil
	}
	return content, err == nil, err
}

// Pending is a source that has sent lines but has no schema yet.
type Pending struct {
	Service string `json:"service"`
	Status  string `json:"status"`
}

// PendingSources lists the namespace's sources awaiting a schema.
func (c *Client) PendingSources(ctx context.Context, namespace string) ([]Pending, error) {
	var out []Pending
	_, err := c.do(ctx, "GET", "/api/sources/pending?namespace="+namespace, nil, &out)
	return out, err
}

// Configure gives a pending source its schema.
func (c *Client) Configure(ctx context.Context, namespace, service string, s Schema) error {
	_, err := c.do(ctx, "POST", "/api/sources/"+namespace+"/"+service+"/configure", s, nil)
	return err
}

// Source is a configured source.
type Source struct {
	Namespace string `json:"namespace"`
	Service   string `json:"service"`
	Status    string `json:"status"`
}

// Sources lists the configured sources.
func (c *Client) Sources(ctx context.Context) ([]Source, error) {
	var out []Source
	_, err := c.do(ctx, "GET", "/api/sources", nil, &out)
	return out, err
}
