package server

import (
	"context"
	"net/http"
	"testing"
)

func TestAdminRoleRevoked(t *testing.T) {
	s, pb, ml := accountsSite(t)
	c := adminLogin(t, s, pb, ml)
	u, err := pb.FindUserByEmail(context.Background(), "admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if rec := s.get("/admin", c); rec.Code != http.StatusOK {
		t.Fatalf("admin before demote = %d", rec.Code)
	}
	pb.setRole(u.ID, "user")
	if rec := s.get("/admin", c); rec.Code != http.StatusForbidden {
		t.Errorf("admin after demote = %d, want 403", rec.Code)
	}
	pb.setRole(u.ID, "admin")
	if rec := s.get("/admin", c); rec.Code != http.StatusOK {
		t.Errorf("admin after restore = %d", rec.Code)
	}
	if err := pb.DeleteUser(context.Background(), u.ID); err != nil {
		t.Fatal(err)
	}
	if rec := s.get("/admin", c); rec.Code != http.StatusForbidden {
		t.Errorf("admin after delete = %d, want 403", rec.Code)
	}
}

func TestDavRevokedAdmin(t *testing.T) {
	s, pb, _ := accountsSite(t)
	setDavPassword(t, s, pb)
	u, err := pb.FindUserByEmail(context.Background(), "adm@example.com")
	if err != nil {
		t.Fatal(err)
	}
	propfind := func() int {
		return s.dav("PROPFIND", "/dav/", "any", davPassword, nil, map[string]string{"Depth": "0"}).Code
	}
	if got := propfind(); got != http.StatusMultiStatus {
		t.Fatalf("dav before demote = %d", got)
	}
	pb.setRole(u.ID, "user")
	if got := propfind(); got != http.StatusUnauthorized {
		t.Errorf("dav after demote = %d, want 401", got)
	}
	pb.setRole(u.ID, "admin")
	if got := propfind(); got != http.StatusMultiStatus {
		t.Errorf("dav after restore = %d", got)
	}
	if err := pb.DeleteUser(context.Background(), u.ID); err != nil {
		t.Fatal(err)
	}
	if got := propfind(); got != http.StatusUnauthorized {
		t.Errorf("dav after delete = %d, want 401", got)
	}
}
