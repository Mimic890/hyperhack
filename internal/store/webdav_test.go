package store

import (
	"context"
	"testing"
	"time"
)

func TestWebDAVPasswords(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	if err := s.UpsertUser(ctx, User{ID: "u1", Email: "a@example.com", Name: "A", Role: RoleAdmin, Created: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertUser(ctx, User{ID: "u2", Email: "b@example.com", Name: "B", Role: "user", Created: now}); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := s.WebDAVPassword(ctx, "u1"); err != nil || ok {
		t.Fatalf("empty = %v, %v", ok, err)
	}
	if err := s.SetWebDAVPassword(ctx, "u1", "hash1", now); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWebDAVPassword(ctx, "u2", "hash2", now); err != nil {
		t.Fatal(err)
	}
	h, created, ok, err := s.WebDAVPassword(ctx, "u1")
	if err != nil || !ok || h != "hash1" || !created.Equal(now) {
		t.Errorf("read = %q %v %v %v", h, created, ok, err)
	}
	// Every stored hash is listed; the service checks the owner's PocketBase role.
	hashes, err := s.WebDAVHashes(ctx)
	if err != nil || len(hashes) != 2 || hashes[0] != "hash1" || hashes[1] != "hash2" {
		t.Errorf("hashes = %v, %v", hashes, err)
	}
	if owner, ok, err := s.WebDAVOwner(ctx, "hash2"); err != nil || !ok || owner != "u2" {
		t.Errorf("owner = %q %v %v", owner, ok, err)
	}
	// A second set replaces the hash.
	if err := s.SetWebDAVPassword(ctx, "u1", "hash1b", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	hashes, err = s.WebDAVHashes(ctx)
	if err != nil || len(hashes) != 2 || hashes[0] != "hash1b" {
		t.Errorf("replaced = %v, %v", hashes, err)
	}
	// Deleting the user drops the password; clearing drops it too.
	if err := s.ClearWebDAVPassword(ctx, "u2"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := s.WebDAVPassword(ctx, "u2"); err != nil || ok {
		t.Errorf("cleared = %v, %v", ok, err)
	}
	hashes, err = s.WebDAVHashes(ctx)
	if err != nil || len(hashes) != 1 || hashes[0] != "hash1b" {
		t.Errorf("after clear = %v, %v", hashes, err)
	}
	if err := s.DeleteUser(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	hashes, err = s.WebDAVHashes(ctx)
	if err != nil || len(hashes) != 0 {
		t.Errorf("after delete = %v, %v", hashes, err)
	}
}
