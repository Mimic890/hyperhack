// Package pocketbase is a small client for the PocketBase superuser and user
// records API.
package pocketbase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// User is the subset of a users record the service uses.
type User struct {
	ID       string
	Email    string
	Name     string
	Role     string
	Verified bool
	Created  time.Time
}

var (
	ErrInvalidCredentials = errors.New("pocketbase: invalid credentials")
	ErrEmailExists        = errors.New("pocketbase: email already exists")
	ErrNotFound           = errors.New("pocketbase: not found")
)

const (
	timeLayout  = "2006-01-02 15:04:05.000Z"
	tokenTTL    = 10 * time.Minute
	usersPath   = "/api/collections/users"
	recordsPath = "/api/collections/users/records"
)

// Client talks to one PocketBase instance.
type Client struct {
	baseURL  string
	email    string
	password string
	http     *http.Client
	mu       sync.Mutex
	token    string
	tokenAt  time.Time
}

// New returns a client rooted at baseURL.
func New(baseURL, superuserEmail, superuserPassword string) *Client {
	return &Client{
		baseURL:  strings.TrimRight(baseURL, "/"),
		email:    superuserEmail,
		password: superuserPassword,
		http:     &http.Client{Timeout: 10 * time.Second},
	}
}

// EnsureUsersCollection creates the users auth collection when missing, adds
// the role field when missing, and makes all record rules superuser-only.
func (c *Client) EnsureUsersCollection(ctx context.Context) error {
	const op = "ensure users collection"
	status, data, err := c.doSuperuser(ctx, http.MethodGet, usersPath, nil, nil)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return c.createUsersCollection(ctx)
	}
	if status != http.StatusOK {
		return statusError(op, status, data)
	}
	var col struct {
		Fields     []json.RawMessage `json:"fields"`
		ListRule   json.RawMessage   `json:"listRule"`
		ViewRule   json.RawMessage   `json:"viewRule"`
		CreateRule json.RawMessage   `json:"createRule"`
		UpdateRule json.RawMessage   `json:"updateRule"`
		DeleteRule json.RawMessage   `json:"deleteRule"`
	}
	if err := json.Unmarshal(data, &col); err != nil {
		return fmt.Errorf("pocketbase: %s: decode: %w", op, err)
	}

	patch := map[string]any{}
	hasRole := false
	for _, raw := range col.Fields {
		var f struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(raw, &f); err == nil && f.Name == "role" {
			hasRole = true
			break
		}
	}
	if !hasRole {
		raw, err := json.Marshal(newRoleField(""))
		if err != nil {
			return fmt.Errorf("pocketbase: %s: encode role field: %w", op, err)
		}
		patch["fields"] = append(append([]json.RawMessage{}, col.Fields...), raw)
	}
	for key, raw := range map[string]json.RawMessage{
		"listRule":   col.ListRule,
		"viewRule":   col.ViewRule,
		"createRule": col.CreateRule,
		"updateRule": col.UpdateRule,
		"deleteRule": col.DeleteRule,
	} {
		if !isJSONNull(raw) {
			patch[key] = nil
		}
	}
	if len(patch) == 0 {
		return nil
	}
	return c.patchUsersCollection(ctx, patch, !hasRole)
}

type roleField struct {
	ID        string   `json:"id,omitempty"`
	Name      string   `json:"name"`
	Type      string   `json:"type"`
	Required  bool     `json:"required"`
	Values    []string `json:"values"`
	MaxSelect int      `json:"maxSelect"`
}

func newRoleField(id string) roleField {
	return roleField{
		ID:        id,
		Name:      "role",
		Type:      "select",
		Required:  false,
		Values:    []string{"user", "admin"},
		MaxSelect: 1,
	}
}

func (c *Client) patchUsersCollection(ctx context.Context, patch map[string]any, addingRole bool) error {
	const op = "update users collection"
	status, data, err := c.doSuperuser(ctx, http.MethodPatch, usersPath, nil, patch)
	if err != nil {
		return err
	}
	if addingRole && (status == http.StatusBadRequest || status == http.StatusUnprocessableEntity) {
		fields, ok := patch["fields"].([]json.RawMessage)
		if ok && len(fields) > 0 {
			raw, err := json.Marshal(newRoleField("select_role_users"))
			if err != nil {
				return fmt.Errorf("pocketbase: %s: encode role field: %w", op, err)
			}
			retry := make(map[string]any, len(patch))
			for k, v := range patch {
				retry[k] = v
			}
			retry["fields"] = append(append([]json.RawMessage{}, fields[:len(fields)-1]...), raw)
			status, data, err = c.doSuperuser(ctx, http.MethodPatch, usersPath, nil, retry)
			if err != nil {
				return err
			}
		}
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		return statusError(op, status, data)
	}
	return nil
}

func (c *Client) createUsersCollection(ctx context.Context) error {
	const op = "create users collection"
	nameRaw, err := json.Marshal(struct {
		Name string `json:"name"`
		Type string `json:"type"`
		Max  int    `json:"max"`
	}{Name: "name", Type: "text", Max: 40})
	if err != nil {
		return fmt.Errorf("pocketbase: %s: encode name field: %w", op, err)
	}
	roleRaw, err := json.Marshal(newRoleField(""))
	if err != nil {
		return fmt.Errorf("pocketbase: %s: encode role field: %w", op, err)
	}
	body := map[string]any{
		"name":         "users",
		"type":         "auth",
		"fields":       []json.RawMessage{nameRaw, roleRaw},
		"passwordAuth": map[string]any{"enabled": true},
		"authRule":     "",
		"listRule":     nil,
		"viewRule":     nil,
		"createRule":   nil,
		"updateRule":   nil,
		"deleteRule":   nil,
	}
	status, data, err := c.doSuperuser(ctx, http.MethodPost, "/api/collections", nil, body)
	if err != nil {
		return err
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		roleRaw, err = json.Marshal(newRoleField("select_role_users"))
		if err != nil {
			return fmt.Errorf("pocketbase: %s: encode role field: %w", op, err)
		}
		body["fields"] = []json.RawMessage{nameRaw, roleRaw}
		status, data, err = c.doSuperuser(ctx, http.MethodPost, "/api/collections", nil, body)
		if err != nil {
			return err
		}
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return statusError(op, status, data)
	}
	return nil
}

// CreateUser creates an unverified user with role "user".
func (c *Client) CreateUser(ctx context.Context, email, password, name string) (User, error) {
	const op = "create user"
	status, data, err := c.doSuperuser(ctx, http.MethodPost, recordsPath, nil, map[string]any{
		"email":           email,
		"password":        password,
		"passwordConfirm": password,
		"name":            name,
		"role":            "user",
		"verified":        false,
	})
	if err != nil {
		return User{}, err
	}
	if status != http.StatusOK && status != http.StatusCreated {
		e := parseError(status, data)
		if status == http.StatusBadRequest && e.emailNotUnique() {
			return User{}, fmt.Errorf("pocketbase: %s: status %d: %s: %w", op, status, e.Message, ErrEmailExists)
		}
		return User{}, fmt.Errorf("pocketbase: %s: status %d: %s", op, status, e.Message)
	}
	var rec record
	if err := json.Unmarshal(data, &rec); err != nil {
		return User{}, fmt.Errorf("pocketbase: %s: decode: %w", op, err)
	}
	return rec.user()
}

// FindUserByEmail returns the user with the given email.
func (c *Client) FindUserByEmail(ctx context.Context, email string) (User, error) {
	const op = "find user by email"
	q := url.Values{}
	q.Set("perPage", "1")
	q.Set("filter", `(email="`+escapeFilter(email)+`")`)
	status, data, err := c.doSuperuser(ctx, http.MethodGet, recordsPath, q, nil)
	if err != nil {
		return User{}, err
	}
	if status != http.StatusOK {
		return User{}, statusError(op, status, data)
	}
	var list struct {
		Items []record `json:"items"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return User{}, fmt.Errorf("pocketbase: %s: decode: %w", op, err)
	}
	if len(list.Items) == 0 {
		return User{}, fmt.Errorf("pocketbase: %s: %w", op, ErrNotFound)
	}
	return list.Items[0].user()
}

// GetUser returns the user with the given id.
func (c *Client) GetUser(ctx context.Context, id string) (User, error) {
	const op = "get user"
	status, data, err := c.doSuperuser(ctx, http.MethodGet, recordsPath+"/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return User{}, err
	}
	if status == http.StatusNotFound {
		return User{}, fmt.Errorf("pocketbase: %s: %w", op, ErrNotFound)
	}
	if status != http.StatusOK {
		return User{}, statusError(op, status, data)
	}
	var rec record
	if err := json.Unmarshal(data, &rec); err != nil {
		return User{}, fmt.Errorf("pocketbase: %s: decode: %w", op, err)
	}
	return rec.user()
}

// AuthWithPassword checks the user's email and password.
func (c *Client) AuthWithPassword(ctx context.Context, email, password string) (User, error) {
	const op = "auth with password"
	status, data, err := c.request(ctx, http.MethodPost, usersPath+"/auth-with-password", nil, map[string]string{
		"identity": email,
		"password": password,
	}, "")
	if err != nil {
		return User{}, err
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		e := parseError(status, data)
		return User{}, fmt.Errorf("pocketbase: %s: status %d: %s: %w", op, status, e.Message, ErrInvalidCredentials)
	}
	if status != http.StatusOK {
		return User{}, statusError(op, status, data)
	}
	var out struct {
		Token  string `json:"token"`
		Record record `json:"record"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return User{}, fmt.Errorf("pocketbase: %s: decode: %w", op, err)
	}
	return out.Record.user()
}

// SetVerified updates the user's verified flag.
func (c *Client) SetVerified(ctx context.Context, id string, verified bool) error {
	return c.patchUser(ctx, "set verified", id, map[string]any{"verified": verified})
}

// SetName updates the user's display name.
func (c *Client) SetName(ctx context.Context, id, name string) error {
	return c.patchUser(ctx, "set name", id, map[string]any{"name": name})
}

// SetPassword updates the user's password.
func (c *Client) SetPassword(ctx context.Context, id, password string) error {
	return c.patchUser(ctx, "set password", id, map[string]any{
		"password":        password,
		"passwordConfirm": password,
	})
}

// DeleteUser removes the user; a missing user is treated as deleted.
func (c *Client) DeleteUser(ctx context.Context, id string) error {
	const op = "delete user"
	status, data, err := c.doSuperuser(ctx, http.MethodDelete, recordsPath+"/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return err
	}
	if status == http.StatusNoContent || status == http.StatusNotFound || status == http.StatusOK {
		return nil
	}
	return statusError(op, status, data)
}

// ListUnverifiedBefore returns every unverified user created before the given
// time, following all result pages.
func (c *Client) ListUnverifiedBefore(ctx context.Context, before time.Time) ([]User, error) {
	const op = "list unverified users"
	var users []User
	for page := 1; ; page++ {
		q := url.Values{}
		q.Set("perPage", "500")
		q.Set("page", strconv.Itoa(page))
		q.Set("filter", fmt.Sprintf(`(verified=false&&created<"%s")`, escapeFilter(before.UTC().Format(timeLayout))))
		status, data, err := c.doSuperuser(ctx, http.MethodGet, recordsPath, q, nil)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, statusError(op, status, data)
		}
		var out struct {
			TotalPages int      `json:"totalPages"`
			Items      []record `json:"items"`
		}
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, fmt.Errorf("pocketbase: %s: decode: %w", op, err)
		}
		for _, rec := range out.Items {
			u, err := rec.user()
			if err != nil {
				return nil, err
			}
			users = append(users, u)
		}
		if len(out.Items) == 0 || page >= out.TotalPages {
			break
		}
	}
	return users, nil
}

func (c *Client) patchUser(ctx context.Context, op, id string, body map[string]any) error {
	status, data, err := c.doSuperuser(ctx, http.MethodPatch, recordsPath+"/"+url.PathEscape(id), nil, body)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return fmt.Errorf("pocketbase: %s: %w", op, ErrNotFound)
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		return statusError(op, status, data)
	}
	return nil
}

type record struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	Verified bool   `json:"verified"`
	Created  string `json:"created"`
}

func (r record) user() (User, error) {
	created, err := time.Parse(timeLayout, r.Created)
	if err != nil {
		return User{}, fmt.Errorf("pocketbase: parse created %q: %w", r.Created, err)
	}
	return User{
		ID:       r.ID,
		Email:    r.Email,
		Name:     r.Name,
		Role:     r.Role,
		Verified: r.Verified,
		Created:  created,
	}, nil
}

func (c *Client) doSuperuser(ctx context.Context, method, path string, query url.Values, body any) (int, []byte, error) {
	token, err := c.superuserToken(ctx, false)
	if err != nil {
		return 0, nil, err
	}
	status, data, err := c.request(ctx, method, path, query, body, token)
	if err != nil {
		return 0, nil, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		token, err = c.superuserToken(ctx, true)
		if err != nil {
			return 0, nil, err
		}
		return c.request(ctx, method, path, query, body, token)
	}
	return status, data, nil
}

func (c *Client) superuserToken(ctx context.Context, refresh bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !refresh && c.token != "" && time.Since(c.tokenAt) < tokenTTL {
		return c.token, nil
	}
	token, err := c.authSuperuser(ctx)
	if err != nil {
		c.token = ""
		return "", err
	}
	c.token = token
	c.tokenAt = time.Now()
	return token, nil
}

func (c *Client) authSuperuser(ctx context.Context) (string, error) {
	status, data, err := c.request(ctx, http.MethodPost, "/api/collections/_superusers/auth-with-password", nil, map[string]string{
		"identity": c.email,
		"password": c.password,
	}, "")
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		e := parseError(status, data)
		return "", fmt.Errorf("pocketbase: superuser auth: status %d: %s", status, e.Message)
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("pocketbase: superuser auth: decode: %w", err)
	}
	if out.Token == "" {
		return "", errors.New("pocketbase: superuser auth returned no token")
	}
	return out.Token, nil
}

func (c *Client) request(ctx context.Context, method, path string, query url.Values, body any, token string) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, fmt.Errorf("pocketbase: encode request: %w", err)
		}
		rd = bytes.NewReader(raw)
	}
	u := c.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, nil, fmt.Errorf("pocketbase: build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("pocketbase: request: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return 0, nil, fmt.Errorf("pocketbase: read response: %w", err)
	}
	return resp.StatusCode, data, nil
}

type apiError struct {
	Status  int                        `json:"status"`
	Message string                     `json:"message"`
	Data    map[string]json.RawMessage `json:"data"`
}

func parseError(status int, body []byte) apiError {
	var e apiError
	if err := json.Unmarshal(body, &e); err != nil || (e.Status == 0 && e.Message == "") {
		e.Message = strings.TrimSpace(string(body))
	}
	if e.Status == 0 {
		e.Status = status
	}
	if e.Message == "" {
		e.Message = http.StatusText(status)
	}
	return e
}

func (e apiError) emailNotUnique() bool {
	raw, ok := e.Data["email"]
	if !ok {
		return false
	}
	var field struct {
		Code string `json:"code"`
	}
	return json.Unmarshal(raw, &field) == nil && field.Code == "validation_not_unique"
}

func statusError(op string, status int, body []byte) error {
	e := parseError(status, body)
	return fmt.Errorf("pocketbase: %s: status %d: %s", op, status, e.Message)
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func escapeFilter(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return strings.ReplaceAll(s, `"`, `\"`)
}
