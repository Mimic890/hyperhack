package pocketbase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeUser struct {
	ID       string
	Email    string
	Password string
	Name     string
	Role     string
	Verified bool
	Created  string
}

func (u *fakeUser) record() map[string]any {
	return map[string]any{
		"id":              u.ID,
		"collectionId":    "pbc_users",
		"collectionName":  "users",
		"created":         u.Created,
		"updated":         u.Created,
		"email":           u.Email,
		"emailVisibility": false,
		"verified":        u.Verified,
		"name":            u.Name,
		"role":            u.Role,
	}
}

type fakePB struct {
	srv *httptest.Server

	mu          sync.Mutex
	email       string
	password    string
	authCalls   int
	validTokens map[string]bool

	forceStatus  int
	alwaysStatus int

	collection   map[string]json.RawMessage
	patchCalls   int
	createCalls  int
	lastPatch    map[string]json.RawMessage
	lastCreate   map[string]json.RawMessage
	rejectRoleID bool

	users            []*fakeUser
	nextID           int
	pageSize         int
	listCalls        int
	lastFilter       string
	listQueries      []url.Values
	lastRecordCreate map[string]any
}

type fakeStats struct {
	authCalls        int
	patchCalls       int
	createCalls      int
	listCalls        int
	lastFilter       string
	listQueries      []url.Values
	lastPatch        map[string]json.RawMessage
	lastCreate       map[string]json.RawMessage
	lastRecordCreate map[string]any
	collection       map[string]json.RawMessage
}

func newFakePB(t *testing.T, withCollection bool) *fakePB {
	t.Helper()
	f := &fakePB{
		email:       "root@example.com",
		password:    "su-password",
		validTokens: map[string]bool{},
	}
	if withCollection {
		f.collection = initialCollection()
	}
	f.srv = httptest.NewServer(f.handler())
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakePB) client() *Client {
	return New(f.srv.URL+"/", f.email, f.password)
}

func initialCollection() map[string]json.RawMessage {
	fields := []json.RawMessage{
		json.RawMessage(`{"id":"text_name","name":"name","type":"text","max":255,"required":false}`),
		json.RawMessage(`{"id":"email","name":"email","type":"email","required":true}`),
		json.RawMessage(`{"id":"text_avatar","name":"avatar","type":"file","maxSelect":1}`),
	}
	rawFields, _ := json.Marshal(fields)
	return map[string]json.RawMessage{
		"id":           json.RawMessage(`"pbc_users"`),
		"name":         json.RawMessage(`"users"`),
		"type":         json.RawMessage(`"auth"`),
		"fields":       rawFields,
		"listRule":     json.RawMessage(`""`),
		"viewRule":     json.RawMessage(`""`),
		"createRule":   json.RawMessage(`""`),
		"updateRule":   json.RawMessage(`""`),
		"deleteRule":   json.RawMessage(`""`),
		"authRule":     json.RawMessage(`""`),
		"passwordAuth": json.RawMessage(`{"enabled":true,"identityFields":["email"]}`),
	}
}

func cloneRawMap(in map[string]json.RawMessage) map[string]json.RawMessage {
	if in == nil {
		return nil
	}
	out := make(map[string]json.RawMessage, len(in))
	for k, v := range in {
		out[k] = append(json.RawMessage(nil), v...)
	}
	return out
}

func (f *fakePB) stats() fakeStats {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := fakeStats{
		authCalls:        f.authCalls,
		patchCalls:       f.patchCalls,
		createCalls:      f.createCalls,
		listCalls:        f.listCalls,
		lastFilter:       f.lastFilter,
		lastPatch:        cloneRawMap(f.lastPatch),
		lastCreate:       cloneRawMap(f.lastCreate),
		lastRecordCreate: f.lastRecordCreate,
		collection:       cloneRawMap(f.collection),
	}
	for _, q := range f.listQueries {
		cp := url.Values{}
		for k, v := range q {
			cp[k] = append([]string(nil), v...)
		}
		s.listQueries = append(s.listQueries, cp)
	}
	return s
}

func (f *fakePB) seedUser(email, password, name string, verified bool, created string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	u := &fakeUser{
		ID:       fmt.Sprintf("rec%d", f.nextID),
		Email:    email,
		Password: password,
		Name:     name,
		Role:     "user",
		Verified: verified,
		Created:  created,
	}
	f.users = append(f.users, u)
	return u.ID
}

func (f *fakePB) setRoleAndNullRules() {
	f.mu.Lock()
	defer f.mu.Unlock()
	var fields []json.RawMessage
	_ = json.Unmarshal(f.collection["fields"], &fields)
	fields = append(fields, json.RawMessage(`{"id":"select_role_users","name":"role","type":"select","required":false,"values":["user","admin"],"maxSelect":1}`))
	f.collection["fields"], _ = json.Marshal(fields)
	for _, k := range []string{"listRule", "viewRule", "createRule", "updateRule", "deleteRule"} {
		f.collection[k] = json.RawMessage(`null`)
	}
}

func collectionFieldMaps(t *testing.T, col map[string]json.RawMessage) []map[string]any {
	t.Helper()
	var raws []json.RawMessage
	if err := json.Unmarshal(col["fields"], &raws); err != nil {
		t.Fatalf("decode fields: %v", err)
	}
	out := make([]map[string]any, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &out[i]); err != nil {
			t.Fatalf("decode field %d: %v", i, err)
		}
	}
	return out
}

func fieldByName(t *testing.T, fields []map[string]any, name string) map[string]any {
	t.Helper()
	for _, f := range fields {
		if f["name"] == name {
			return f
		}
	}
	t.Fatalf("field %q not found", name)
	return nil
}

func TestEnsureUsersCollectionAddsRoleAndRules(t *testing.T) {
	f := newFakePB(t, true)
	c := f.client()
	ctx := context.Background()

	if err := c.EnsureUsersCollection(ctx); err != nil {
		t.Fatalf("first ensure: %v", err)
	}
	s := f.stats()
	if s.patchCalls != 1 {
		t.Fatalf("patch calls = %d, want 1", s.patchCalls)
	}
	if _, ok := s.lastPatch["authRule"]; ok {
		t.Error("authRule was sent in patch")
	}
	if _, ok := s.lastPatch["passwordAuth"]; ok {
		t.Error("passwordAuth was sent in patch")
	}
	if got := string(s.collection["authRule"]); got != `""` {
		t.Errorf("authRule = %s, want \"\"", got)
	}
	if got := string(s.collection["passwordAuth"]); !strings.Contains(got, `"enabled":true`) {
		t.Errorf("passwordAuth changed: %s", got)
	}
	for _, rule := range []string{"listRule", "viewRule", "createRule", "updateRule", "deleteRule"} {
		if got := strings.TrimSpace(string(s.collection[rule])); got != "null" {
			t.Errorf("%s = %s, want null", rule, got)
		}
	}
	fields := collectionFieldMaps(t, s.collection)
	if len(fields) != 4 {
		t.Fatalf("fields = %d, want 4", len(fields))
	}
	name := fieldByName(t, fields, "name")
	if name["id"] != "text_name" || name["max"] != float64(255) {
		t.Errorf("name field changed: %v", name)
	}
	avatar := fieldByName(t, fields, "avatar")
	if avatar["id"] != "text_avatar" {
		t.Errorf("avatar field changed: %v", avatar)
	}
	role := fieldByName(t, fields, "role")
	if role["type"] != "select" || role["required"] != false || role["maxSelect"] != float64(1) {
		t.Errorf("role field = %v", role)
	}
	values, ok := role["values"].([]any)
	if !ok || len(values) != 2 || values[0] != "user" || values[1] != "admin" {
		t.Errorf("role values = %v", role["values"])
	}

	if err := c.EnsureUsersCollection(ctx); err != nil {
		t.Fatalf("second ensure: %v", err)
	}
	if s = f.stats(); s.patchCalls != 1 {
		t.Fatalf("second ensure patched: calls = %d", s.patchCalls)
	}
}

func TestEnsureUsersCollectionNoop(t *testing.T) {
	f := newFakePB(t, true)
	f.setRoleAndNullRules()
	c := f.client()
	if err := c.EnsureUsersCollection(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := f.stats(); s.patchCalls != 0 {
		t.Fatalf("patch calls = %d, want 0", s.patchCalls)
	}
}

func TestEnsureUsersCollectionRetriesWithFieldID(t *testing.T) {
	f := newFakePB(t, true)
	f.rejectRoleID = true
	c := f.client()
	if err := c.EnsureUsersCollection(context.Background()); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	s := f.stats()
	if s.patchCalls != 2 {
		t.Fatalf("patch calls = %d, want 2", s.patchCalls)
	}
	fields := collectionFieldMaps(t, s.collection)
	role := fieldByName(t, fields, "role")
	if role["id"] != "select_role_users" {
		t.Errorf("role id = %v", role["id"])
	}
	if got := string(s.collection["authRule"]); got != `""` {
		t.Errorf("authRule = %s", got)
	}
}

func TestEnsureUsersCollectionCreatesMissing(t *testing.T) {
	f := newFakePB(t, false)
	c := f.client()
	if err := c.EnsureUsersCollection(context.Background()); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	s := f.stats()
	if s.createCalls != 1 || s.patchCalls != 0 {
		t.Fatalf("create calls = %d, patch calls = %d", s.createCalls, s.patchCalls)
	}
	if string(s.collection["name"]) != `"users"` || string(s.collection["type"]) != `"auth"` {
		t.Fatalf("collection = %v", s.collection)
	}
	fields := collectionFieldMaps(t, s.collection)
	if len(fields) != 2 {
		t.Fatalf("fields = %d, want 2", len(fields))
	}
	name := fieldByName(t, fields, "name")
	if name["type"] != "text" || name["max"] != float64(40) {
		t.Errorf("name field = %v", name)
	}
	role := fieldByName(t, fields, "role")
	if role["type"] != "select" || role["maxSelect"] != float64(1) {
		t.Errorf("role field = %v", role)
	}
	if got := string(s.collection["passwordAuth"]); !strings.Contains(got, `"enabled":true`) {
		t.Errorf("passwordAuth = %s", got)
	}
	if got := string(s.collection["authRule"]); got != `""` {
		t.Errorf("authRule = %s, want \"\"", got)
	}
}

func TestCreateUser(t *testing.T) {
	f := newFakePB(t, true)
	c := f.client()
	ctx := context.Background()

	u, err := c.CreateUser(ctx, "alice@example.com", "s3cret-pass", "Alice")
	if err != nil {
		t.Fatal(err)
	}
	if u.ID == "" || u.Email != "alice@example.com" || u.Name != "Alice" || u.Role != "user" || u.Verified {
		t.Fatalf("user = %+v", u)
	}
	if u.Created.IsZero() {
		t.Fatal("created is zero")
	}
	s := f.stats()
	if s.lastRecordCreate["passwordConfirm"] != "s3cret-pass" || s.lastRecordCreate["role"] != "user" || s.lastRecordCreate["verified"] != false {
		t.Errorf("create body = %v", s.lastRecordCreate)
	}

	_, err = c.CreateUser(ctx, "alice@example.com", "other-s3cret", "Alice 2")
	if !errors.Is(err, ErrEmailExists) {
		t.Fatalf("duplicate err = %v", err)
	}
	if !strings.Contains(err.Error(), "status 400") || !strings.Contains(err.Error(), "Failed to create record.") {
		t.Errorf("duplicate err lacks status/message: %v", err)
	}
	if strings.Contains(err.Error(), "other-s3cret") {
		t.Errorf("duplicate err leaks password: %v", err)
	}
}

func TestFindUserByEmail(t *testing.T) {
	f := newFakePB(t, true)
	f.seedUser("alice@example.com", "s3cret-pass", "Alice", true, "2026-12-29 19:00:00.000Z")
	c := f.client()
	ctx := context.Background()

	u, err := c.FindUserByEmail(ctx, "alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if u.Email != "alice@example.com" || u.Name != "Alice" || !u.Verified {
		t.Fatalf("user = %+v", u)
	}
	if s := f.stats(); s.lastFilter != `(email="alice@example.com")` {
		t.Errorf("filter = %q", s.lastFilter)
	}
	if _, err := c.FindUserByEmail(ctx, "nobody@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}

	weird := `a"b\c@example.com`
	f.seedUser(weird, "s3cret-pass", "Weird", true, "2026-12-29 19:01:00.000Z")
	if _, err := c.FindUserByEmail(ctx, weird); err != nil {
		t.Fatalf("escaped email lookup: %v", err)
	}
	if s := f.stats(); s.lastFilter != `(email="a\"b\\c@example.com")` {
		t.Errorf("escaped filter = %q", s.lastFilter)
	}
}

func TestGetUser(t *testing.T) {
	f := newFakePB(t, true)
	id := f.seedUser("alice@example.com", "s3cret-pass", "Alice", true, "2026-12-29 19:00:00.000Z")
	c := f.client()
	ctx := context.Background()

	u, err := c.GetUser(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != id || u.Email != "alice@example.com" {
		t.Fatalf("user = %+v", u)
	}
	if _, err := c.GetUser(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}
}

func TestUserUpdatesAndDelete(t *testing.T) {
	f := newFakePB(t, true)
	id := f.seedUser("alice@example.com", "old-pass-1", "Alice", false, "2026-12-29 19:00:00.000Z")
	c := f.client()
	ctx := context.Background()

	if err := c.SetVerified(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if u, err := c.GetUser(ctx, id); err != nil || !u.Verified {
		t.Fatalf("after verify: %+v, %v", u, err)
	}
	if err := c.SetName(ctx, id, "Alicia"); err != nil {
		t.Fatal(err)
	}
	if u, err := c.GetUser(ctx, id); err != nil || u.Name != "Alicia" {
		t.Fatalf("after rename: %+v, %v", u, err)
	}
	if err := c.SetPassword(ctx, id, "new-pass-2"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AuthWithPassword(ctx, "alice@example.com", "new-pass-2"); err != nil {
		t.Fatalf("new password: %v", err)
	}
	if err := c.SetName(ctx, "missing", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing set name err = %v", err)
	}
	if err := c.DeleteUser(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetUser(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete err = %v", err)
	}
	if err := c.DeleteUser(ctx, id); err != nil {
		t.Fatalf("second delete err = %v", err)
	}
}

func TestAuthWithPassword(t *testing.T) {
	f := newFakePB(t, true)
	f.seedUser("alice@example.com", "good-pass-1", "Alice", false, "2026-12-29 19:00:00.000Z")
	c := f.client()
	ctx := context.Background()

	u, err := c.AuthWithPassword(ctx, "alice@example.com", "good-pass-1")
	if err != nil {
		t.Fatal(err)
	}
	if u.Email != "alice@example.com" || u.Verified {
		t.Fatalf("user = %+v", u)
	}
	_, err = c.AuthWithPassword(ctx, "alice@example.com", "wrong-pass-9")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password err = %v", err)
	}
	if !strings.Contains(err.Error(), "status 400") || !strings.Contains(err.Error(), "Failed to authenticate.") {
		t.Errorf("err lacks status/message: %v", err)
	}
	if strings.Contains(err.Error(), "wrong-pass-9") {
		t.Errorf("err leaks password: %v", err)
	}
	if _, err := c.AuthWithPassword(ctx, "nobody@example.com", "good-pass-1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown email err = %v", err)
	}
}

func TestListUnverifiedBeforePages(t *testing.T) {
	f := newFakePB(t, true)
	f.pageSize = 2
	f.seedUser("a@example.com", "password-a", "A", false, "2026-12-29 19:00:00.000Z")
	f.seedUser("b@example.com", "password-b", "B", false, "2026-12-29 19:10:00.000Z")
	f.seedUser("c@example.com", "password-c", "C", false, "2026-12-29 19:20:00.000Z")
	f.seedUser("v@example.com", "password-v", "V", true, "2026-12-29 19:30:00.000Z")
	f.seedUser("d@example.com", "password-d", "D", false, "2026-12-29 19:40:00.000Z")
	c := f.client()
	ctx := context.Background()

	msk := time.FixedZone("MSK", 3*60*60)
	before := time.Date(2026, 12, 29, 22, 35, 0, 0, msk)
	users, err := c.ListUnverifiedBefore(ctx, before)
	if err != nil {
		t.Fatal(err)
	}
	var emails []string
	for _, u := range users {
		emails = append(emails, u.Email)
	}
	if got := strings.Join(emails, ","); got != "a@example.com,b@example.com,c@example.com" {
		t.Fatalf("emails = %s", got)
	}
	s := f.stats()
	if s.listCalls != 2 {
		t.Fatalf("list calls = %d, want 2", s.listCalls)
	}
	wantFilter := `(verified=false&&created<"2026-12-29 19:35:00.000Z")`
	if s.lastFilter != wantFilter {
		t.Errorf("filter = %q, want %q", s.lastFilter, wantFilter)
	}
	if len(s.listQueries) != 2 {
		t.Fatalf("queries = %d", len(s.listQueries))
	}
	for i, page := range []string{"1", "2"} {
		q := s.listQueries[i]
		if q.Get("page") != page || q.Get("perPage") != "500" {
			t.Errorf("query %d = %v", i, q)
		}
		if q.Get("filter") != wantFilter {
			t.Errorf("query %d filter = %q", i, q.Get("filter"))
		}
	}

	empty, err := c.ListUnverifiedBefore(ctx, time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("empty result = %v", empty)
	}
}

func TestReauthAfter401And403(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			f := newFakePB(t, true)
			id := f.seedUser("alice@example.com", "s3cret-pass", "Alice", true, "2026-12-29 19:00:00.000Z")
			c := f.client()
			ctx := context.Background()

			if _, err := c.GetUser(ctx, id); err != nil {
				t.Fatalf("prime token: %v", err)
			}
			if s := f.stats(); s.authCalls != 1 {
				t.Fatalf("auth calls = %d, want 1", s.authCalls)
			}
			f.mu.Lock()
			f.forceStatus = status
			f.mu.Unlock()
			if _, err := c.GetUser(ctx, id); err != nil {
				t.Fatalf("after %d: %v", status, err)
			}
			if s := f.stats(); s.authCalls != 2 {
				t.Fatalf("auth calls after %d = %d, want 2", status, s.authCalls)
			}
		})
	}
}

func TestReauthStopsAfterOneRetry(t *testing.T) {
	f := newFakePB(t, true)
	id := f.seedUser("alice@example.com", "s3cret-pass", "Alice", true, "2026-12-29 19:00:00.000Z")
	f.mu.Lock()
	f.alwaysStatus = http.StatusUnauthorized
	f.mu.Unlock()
	c := f.client()
	_, err := c.GetUser(context.Background(), id)
	if err == nil || !strings.Contains(err.Error(), "status 401") {
		t.Fatalf("err = %v", err)
	}
	if s := f.stats(); s.authCalls != 2 {
		t.Fatalf("auth calls = %d, want 2", s.authCalls)
	}
}

func TestSuperuserAuthFailure(t *testing.T) {
	f := newFakePB(t, true)
	c := New(f.srv.URL, f.email, "wrong-su-secret")
	_, err := c.GetUser(context.Background(), "any")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "status 400") || !strings.Contains(err.Error(), "Failed to authenticate.") {
		t.Errorf("err lacks status/message: %v", err)
	}
	if strings.Contains(err.Error(), "wrong-su-secret") {
		t.Errorf("err leaks superuser password: %v", err)
	}
}

func (f *fakePB) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/collections/_superusers/auth-with-password" && r.Method == http.MethodPost:
			f.handleSuperAuth(w, r)
		case r.URL.Path == "/api/collections" && r.Method == http.MethodPost:
			f.handleCollectionCreate(w, r)
		case r.URL.Path == "/api/collections/users" && r.Method == http.MethodGet:
			f.handleCollectionGet(w, r)
		case r.URL.Path == "/api/collections/users" && r.Method == http.MethodPatch:
			f.handleCollectionPatch(w, r)
		case r.URL.Path == "/api/collections/users/auth-with-password" && r.Method == http.MethodPost:
			f.handleUserAuth(w, r)
		case r.URL.Path == "/api/collections/users/records" && r.Method == http.MethodPost:
			f.handleRecordCreate(w, r)
		case r.URL.Path == "/api/collections/users/records" && r.Method == http.MethodGet:
			f.handleRecordList(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/collections/users/records/") && r.Method == http.MethodGet:
			f.handleRecordGet(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/collections/users/records/") && r.Method == http.MethodPatch:
			f.handleRecordPatch(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/collections/users/records/") && r.Method == http.MethodDelete:
			f.handleRecordDelete(w, r)
		default:
			writeJSON(w, 404, map[string]any{"status": 404, "message": "not found"})
		}
	})
}

func (f *fakePB) authorize(w http.ResponseWriter, r *http.Request) bool {
	if f.alwaysStatus != 0 {
		writeJSON(w, f.alwaysStatus, map[string]any{"status": f.alwaysStatus, "message": "forced"})
		return false
	}
	if f.forceStatus != 0 {
		st := f.forceStatus
		f.forceStatus = 0
		writeJSON(w, st, map[string]any{"status": st, "message": "forced"})
		return false
	}
	tok := r.Header.Get("Authorization")
	if tok == "" || !f.validTokens[tok] {
		writeJSON(w, 401, map[string]any{"status": 401, "message": "The request requires valid record authorization token."})
		return false
	}
	return true
}

func (f *fakePB) handleSuperAuth(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Identity string `json:"identity"`
		Password string `json:"password"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.authCalls++
	if body.Identity != f.email || body.Password != f.password {
		writeJSON(w, 400, map[string]any{"status": 400, "message": "Failed to authenticate."})
		return
	}
	tok := fmt.Sprintf("su-token-%d", f.authCalls)
	f.validTokens[tok] = true
	writeJSON(w, 200, map[string]any{"token": tok, "record": map[string]any{"id": "su1", "email": f.email}})
}

func (f *fakePB) handleCollectionGet(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.authorize(w, r) {
		return
	}
	if f.collection == nil {
		writeJSON(w, 404, map[string]any{"status": 404, "message": "The requested resource wasn't found."})
		return
	}
	writeRawJSON(w, 200, f.collection)
}

func (f *fakePB) handleCollectionCreate(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.authorize(w, r) {
		return
	}
	f.createCalls++
	var body map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]any{"status": 400, "message": "invalid body"})
		return
	}
	f.lastCreate = cloneRawMap(body)
	if f.rejectRoleID && fieldsMissingRoleID(body["fields"]) {
		writeJSON(w, 400, map[string]any{"status": 400, "message": "field id is required"})
		return
	}
	col := map[string]json.RawMessage{
		"id":         json.RawMessage(`"pbc_users"`),
		"name":       body["name"],
		"type":       body["type"],
		"fields":     body["fields"],
		"listRule":   json.RawMessage(`null`),
		"viewRule":   json.RawMessage(`null`),
		"createRule": json.RawMessage(`null`),
		"updateRule": json.RawMessage(`null`),
		"deleteRule": json.RawMessage(`null`),
	}
	for _, k := range []string{"authRule", "passwordAuth", "listRule", "viewRule", "createRule", "updateRule", "deleteRule"} {
		if v, ok := body[k]; ok {
			col[k] = v
		}
	}
	f.collection = col
	writeRawJSON(w, 200, col)
}

func fieldsMissingRoleID(raw json.RawMessage) bool {
	var fields []json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return false
	}
	for _, f := range fields {
		var fld map[string]json.RawMessage
		if json.Unmarshal(f, &fld) != nil {
			continue
		}
		if string(fld["name"]) == `"role"` && string(fld["id"]) == "" {
			return true
		}
	}
	return false
}

func (f *fakePB) handleCollectionPatch(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.authorize(w, r) {
		return
	}
	if f.collection == nil {
		writeJSON(w, 404, map[string]any{"status": 404, "message": "The requested resource wasn't found."})
		return
	}
	var body map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]any{"status": 400, "message": "invalid body"})
		return
	}
	f.patchCalls++
	f.lastPatch = cloneRawMap(body)
	for _, k := range []string{"authRule", "passwordAuth"} {
		if _, ok := body[k]; ok {
			writeJSON(w, 400, map[string]any{"status": 400, "message": "unexpected " + k})
			return
		}
	}
	if raw, ok := body["fields"]; ok {
		var fields []json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			writeJSON(w, 400, map[string]any{"status": 400, "message": "invalid fields"})
			return
		}
		out := make([]json.RawMessage, len(fields))
		for i, fraw := range fields {
			var fld map[string]json.RawMessage
			if json.Unmarshal(fraw, &fld) != nil {
				writeJSON(w, 400, map[string]any{"status": 400, "message": "invalid field"})
				return
			}
			if string(fld["name"]) == `"role"` && string(fld["id"]) == "" {
				if f.rejectRoleID {
					writeJSON(w, 400, map[string]any{"status": 400, "message": "field id is required"})
					return
				}
				fld["id"] = json.RawMessage(`"select_role_users"`)
				fraw, _ = json.Marshal(fld)
			}
			out[i] = fraw
		}
		body["fields"], _ = json.Marshal(out)
	}
	for k, v := range body {
		f.collection[k] = v
	}
	writeRawJSON(w, 200, f.collection)
}

func (f *fakePB) handleRecordCreate(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.authorize(w, r) {
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]any{"status": 400, "message": "invalid body"})
		return
	}
	f.lastRecordCreate = body
	email, _ := body["email"].(string)
	for _, u := range f.users {
		if u.Email == email {
			writeJSON(w, 400, map[string]any{
				"status":  400,
				"message": "Failed to create record.",
				"data": map[string]any{
					"email": map[string]any{
						"code":    "validation_not_unique",
						"message": "The email is invalid or already exists.",
					},
				},
			})
			return
		}
	}
	f.nextID++
	u := &fakeUser{
		ID:       fmt.Sprintf("rec%d", f.nextID),
		Email:    email,
		Password: stringOf(body["password"]),
		Name:     stringOf(body["name"]),
		Role:     stringOf(body["role"]),
		Verified: boolOf(body["verified"]),
		Created:  f.createdAt(),
	}
	f.users = append(f.users, u)
	writeJSON(w, 200, u.record())
}

func (f *fakePB) createdAt() string {
	return time.Date(2026, 12, 29, 19, 49, 34, 232e6, time.UTC).
		Add(time.Duration(f.nextID) * time.Second).
		Format(timeLayout)
}

func stringOf(v any) string {
	s, _ := v.(string)
	return s
}

func boolOf(v any) bool {
	b, _ := v.(bool)
	return b
}

func (f *fakePB) handleRecordList(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.authorize(w, r) {
		return
	}
	f.listCalls++
	q := r.URL.Query()
	f.listQueries = append(f.listQueries, url.Values(q))
	f.lastFilter = q.Get("filter")
	perPage, _ := strconv.Atoi(q.Get("perPage"))
	if perPage <= 0 {
		perPage = 500
	}
	if f.pageSize > 0 && perPage > f.pageSize {
		perPage = f.pageSize
	}
	page, _ := strconv.Atoi(q.Get("page"))
	if page <= 0 {
		page = 1
	}
	var matched []*fakeUser
	for _, u := range f.users {
		if matchFilter(f.lastFilter, u) {
			matched = append(matched, u)
		}
	}
	sort.SliceStable(matched, func(i, j int) bool {
		if matched[i].Created != matched[j].Created {
			return matched[i].Created < matched[j].Created
		}
		return matched[i].ID < matched[j].ID
	})
	total := len(matched)
	totalPages := 0
	if total > 0 {
		totalPages = (total + perPage - 1) / perPage
	}
	start := (page - 1) * perPage
	if start > total {
		start = total
	}
	end := start + perPage
	if end > total {
		end = total
	}
	items := make([]any, 0, end-start)
	for _, u := range matched[start:end] {
		items = append(items, u.record())
	}
	writeJSON(w, 200, map[string]any{
		"page":       page,
		"perPage":    perPage,
		"totalItems": total,
		"totalPages": totalPages,
		"items":      items,
	})
}

func matchFilter(filter string, u *fakeUser) bool {
	if filter == "" {
		return true
	}
	if strings.HasPrefix(filter, `(email="`) {
		rest := strings.TrimPrefix(filter, `(email="`)
		rest = strings.TrimSuffix(rest, `")`)
		return u.Email == unescapeFilter(rest)
	}
	if strings.Contains(filter, "verified=false") {
		if u.Verified {
			return false
		}
		const marker = `created<"`
		if i := strings.Index(filter, marker); i >= 0 {
			rest := filter[i+len(marker):]
			if j := strings.Index(rest, `"`); j >= 0 {
				return u.Created < rest[:j]
			}
		}
	}
	return false
}

func unescapeFilter(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func (f *fakePB) findUserLocked(id string) *fakeUser {
	for _, u := range f.users {
		if u.ID == id {
			return u
		}
	}
	return nil
}

func (f *fakePB) handleRecordGet(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.authorize(w, r) {
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/collections/users/records/")
	u := f.findUserLocked(id)
	if u == nil {
		writeJSON(w, 404, map[string]any{"status": 404, "message": "The requested resource wasn't found."})
		return
	}
	writeJSON(w, 200, u.record())
}

func (f *fakePB) handleRecordPatch(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.authorize(w, r) {
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/collections/users/records/")
	u := f.findUserLocked(id)
	if u == nil {
		writeJSON(w, 404, map[string]any{"status": 404, "message": "The requested resource wasn't found."})
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]any{"status": 400, "message": "invalid body"})
		return
	}
	if v, ok := body["verified"].(bool); ok {
		u.Verified = v
	}
	if v, ok := body["name"].(string); ok {
		u.Name = v
	}
	if v, ok := body["password"].(string); ok {
		u.Password = v
	}
	writeJSON(w, 200, u.record())
}

func (f *fakePB) handleRecordDelete(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.authorize(w, r) {
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/collections/users/records/")
	for i, u := range f.users {
		if u.ID == id {
			f.users = append(f.users[:i], f.users[i+1:]...)
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *fakePB) handleUserAuth(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var body struct {
		Identity string `json:"identity"`
		Password string `json:"password"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	for _, u := range f.users {
		if u.Email == body.Identity && u.Password == body.Password {
			writeJSON(w, 200, map[string]any{"token": "user-token", "record": u.record()})
			return
		}
	}
	writeJSON(w, 400, map[string]any{"status": 400, "message": "Failed to authenticate."})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeRawJSON(w http.ResponseWriter, status int, raw map[string]json.RawMessage) {
	b, err := json.Marshal(raw)
	if err != nil {
		writeJSON(w, 500, map[string]any{"status": 500, "message": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}
