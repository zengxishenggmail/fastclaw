package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fastclaw-ai/fastclaw/internal/store"
	"github.com/fastclaw-ai/fastclaw/internal/users"
)

// These tests pin the contract behind the /v1 end-user memory-isolation
// fix (see fastclaw-v1-memory-isolation-fix.md).
//
// Root cause being fixed: a `user` body field / `X-Fastclaw-End-User`
// header on an api_key call used to trigger SwitchToAppUser, which
// rebinds the request identity's UserID to the app_user. The chat
// handler then resolves the UserSpace from that switched id — but the
// app_user owns no agents (agents belong to the api_key OWNER), so
// resolveAgent returns nil → 404 "agent not found".
//
// The fix keeps the request identity on the OWNER (so agent resolution
// works) and moves end-user identity to msg.UserID for memory scoping
// only. Therefore: the auth middleware must NOT switch identity on the
// header anymore.

func newAuthTestStore(t *testing.T, ctx context.Context) store.Store {
	t.Helper()
	st, err := store.NewDBStore("sqlite", "file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("NewDBStore: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return st
}

// makeOwnerWithKey creates an owner account + a type=user api_key and
// returns the owner id and the bearer token.
func makeOwnerWithKey(t *testing.T, ctx context.Context, st store.Store) (ownerID, token string) {
	t.Helper()
	accts, err := users.NewAccounts(st)
	if err != nil {
		t.Fatalf("NewAccounts: %v", err)
	}
	owner, err := accts.Create(ctx, users.CreateInput{
		Username: "owner",
		Email:    "owner@example.test",
		Password: "password",
		Role:     users.RoleUser,
	})
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	aks, err := users.NewAPIKeys(st)
	if err != nil {
		t.Fatalf("NewAPIKeys: %v", err)
	}
	_, tok, err := aks.Create(ctx, owner.ID, "test-key", users.APIKeyTypeUser, nil)
	if err != nil {
		t.Fatalf("create apikey: %v", err)
	}
	return owner.ID, tok
}

// TestEndUserHeaderDoesNotSwitchIdentity is the headline regression: with
// the fix, resolve() must leave an api_key identity on the OWNER even when
// X-Fastclaw-End-User is present. Pre-fix this FAILS because the middleware
// switches the identity to the app_user (whose UserSpace has no agents → 404).
func TestEndUserHeaderDoesNotSwitchIdentity(t *testing.T) {
	ctx := context.Background()
	st := newAuthTestStore(t, ctx)
	ownerID, token := makeOwnerWithKey(t, ctx, st)

	resolver, err := NewResolver(st)
	if err != nil {
		t.Fatalf("NewResolver: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set(EndUserHeader, "alice")

	ident, err := resolver.resolve(req)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}

	if ident.EffectiveUserID() != ownerID {
		t.Errorf("EffectiveUserID = %q, want owner %q — the End-User header must NOT switch the request identity (agent resolution needs the owner space)",
			ident.EffectiveUserID(), ownerID)
	}
	if ident.Role == users.RoleAppUser {
		t.Errorf("Role = %q, want it to stay the owner role — header switched identity to app_user (the 404 bug)", ident.Role)
	}
}

// TestNoEndUserStaysOwner is the backward-compat baseline: no header, no
// switch — identity is the owner. This passes both before and after.
func TestNoEndUserStaysOwner(t *testing.T) {
	ctx := context.Background()
	st := newAuthTestStore(t, ctx)
	ownerID, token := makeOwnerWithKey(t, ctx, st)

	resolver, err := NewResolver(st)
	if err != nil {
		t.Fatalf("NewResolver: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	ident, err := resolver.resolve(req)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if ident.EffectiveUserID() != ownerID {
		t.Errorf("EffectiveUserID = %q, want owner %q", ident.EffectiveUserID(), ownerID)
	}
}

// SwitchToAppUser itself must still WORK (the fix only stops the middleware
// from auto-applying it). The /v1/users provisioning endpoint and the chat
// handler's end-user resolution both rely on it to mint/lookup the app_user.
func TestSwitchToAppUserStillResolvesAppUser(t *testing.T) {
	ctx := context.Background()
	st := newAuthTestStore(t, ctx)
	ownerID, token := makeOwnerWithKey(t, ctx, st)

	resolver, err := NewResolver(st)
	if err != nil {
		t.Fatalf("NewResolver: %v", err)
	}
	owner := Identity{} // resolve a fresh identity from the token
	{
		req := httptest.NewRequest(http.MethodGet, "/v1/agents", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		owner, err = resolver.resolve(req)
		if err != nil {
			t.Fatalf("resolve owner: %v", err)
		}
	}

	switched, err := resolver.SwitchToAppUser(ctx, owner, "alice")
	if err != nil {
		t.Fatalf("SwitchToAppUser: %v", err)
	}
	if switched.UserID == "" || switched.UserID == ownerID {
		t.Errorf("switched.UserID = %q, want a distinct app_user id (owner=%q)", switched.UserID, ownerID)
	}
	if switched.Role != users.RoleAppUser {
		t.Errorf("switched.Role = %q, want %q", switched.Role, users.RoleAppUser)
	}
	// Idempotent: same external id → same app_user.
	again, err := resolver.SwitchToAppUser(ctx, owner, "alice")
	if err != nil {
		t.Fatalf("SwitchToAppUser again: %v", err)
	}
	if again.UserID != switched.UserID {
		t.Errorf("app_user not stable: %q vs %q", again.UserID, switched.UserID)
	}
}
