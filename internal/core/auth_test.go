package core

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestArgon2idPasswordHashAndVerify(t *testing.T) {
	t.Parallel()
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword(hash, "correct horse battery staple") {
		t.Fatalf("expected valid password to verify")
	}
	if VerifyPassword(hash, "wrong password") {
		t.Fatalf("expected wrong password to fail verification")
	}
	if _, err := HashPassword("12345"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected short password error, got %v", err)
	}
}

func TestAuthStoreUsersSessionsPATInvitesAndImport(t *testing.T) {
	t.Parallel()
	store, err := NewStore(StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	auth := store.Auth()
	if auth == nil {
		t.Fatalf("expected AuthStore to be non-nil for SQLite store")
	}
	ctx := context.Background()

	// 1. Create initial admin + member
	testAdminPass := "test-fixture-admin-01"
	admin, err := auth.CreateUser(ctx, CreateUserInput{
		Username:    "Alice",
		DisplayName: "Alice Admin",
		Password:    testAdminPass,
		Role:        UserRoleAdmin,
	})
	if err != nil {
		t.Fatalf("CreateUser admin: %v", err)
	}
	if admin.Username != "alice" || admin.Role != UserRoleAdmin {
		t.Fatalf("unexpected admin user: %+v", admin)
	}

	// Guard: cannot disable or demote last active admin
	disableTrue := true
	memberRole := UserRoleMember
	if _, _, err := auth.UpdateUser(ctx, admin.ID, UpdateUserInput{Disabled: &disableTrue}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden disabling last admin, got %v", err)
	}
	if _, _, err := auth.UpdateUser(ctx, admin.ID, UpdateUserInput{Role: &memberRole}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden demoting last admin, got %v", err)
	}

	// 2. Invite flow -> register Bob
	inv, err := auth.CreateInvite(ctx, admin.ID, UserRoleMember, "team invite", 1, 24*time.Hour)
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	bob, err := auth.RegisterWithInvite(ctx, inv.Code, "bob", "Bob Dev", "bobpass123")
	if err != nil {
		t.Fatalf("RegisterWithInvite: %v", err)
	}
	if bob.Role != UserRoleMember {
		t.Fatalf("expected bob member role, got %s", bob.Role)
	}
	// Invite max_uses=1 should now reject reuse
	if _, err := auth.RegisterWithInvite(ctx, inv.Code, "charlie", "Charlie", "pass1234"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected exhausted invite ErrForbidden, got %v", err)
	}

	// 3. Session & PAT lifecycle + immediate revocation on disable
	rawSess, _, err := auth.CreateSession(ctx, bob.ID, "test-ua", time.Hour)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if u, err := auth.ValidateSession(ctx, rawSess); err != nil || u.ID != bob.ID {
		t.Fatalf("ValidateSession failed: u=%v err=%v", u, err)
	}

	createdPAT, err := auth.CreatePersonalToken(ctx, bob.ID, "My Laptop", nil)
	if err != nil {
		t.Fatalf("CreatePersonalToken: %v", err)
	}
	if u, err := auth.ValidatePersonalToken(ctx, createdPAT.Plaintext); err != nil || u.ID != bob.ID {
		t.Fatalf("ValidatePersonalToken failed: u=%v err=%v", u, err)
	}

	// Disable Bob -> session & PAT must immediately fail
	_, revoked, err := auth.UpdateUser(ctx, bob.ID, UpdateUserInput{Disabled: &disableTrue})
	if err != nil || !revoked {
		t.Fatalf("expected bob disabled & revoked, err=%v revoked=%v", err, revoked)
	}
	if _, err := auth.ValidateSession(ctx, rawSess); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected revoked session ErrUnauthorized, got %v", err)
	}
	if _, err := auth.ValidatePersonalToken(ctx, createdPAT.Plaintext); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected revoked PAT ErrUnauthorized, got %v", err)
	}

	// 4. Batch import & DingTalk profile matching
	impRes, _ := auth.ImportUsers(ctx, []ImportUserRecord{
		{Username: "carol", DisplayName: "Carol Ding", DingTalkUnionID: "union_carol_1"},
		{Username: "alice", DisplayName: "Alice Updated"},
	}, true)
	if impRes.Created != 1 || impRes.Updated != 1 || len(impRes.Errors) != 0 {
		t.Fatalf("unexpected import result: %+v", impRes)
	}
	dtUser, created, err := auth.FindOrCreateDingTalkUser(ctx, DingTalkProfile{
		UnionID: "union_carol_1",
		Nick:    "Carol",
	}, DingTalkAuthConfig{})
	if err != nil || created || dtUser.Username != "carol" {
		t.Fatalf("expected DingTalk login to match imported carol: user=%+v created=%v err=%v", dtUser, created, err)
	}
}

func TestMultiUserIsolationEventBusAndLegacyClaim(t *testing.T) {
	t.Parallel()
	store, err := NewStore(StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	// Seed legacy single-user data
	legacyItem, err := store.CreateItem(CreateItemRequest{Kind: KindAsk, Title: "Legacy Ask"})
	if err != nil {
		t.Fatalf("CreateItem legacy: %v", err)
	}
	if _, err := store.CreateNotice(CreateNoticeRequest{Title: "Legacy Notice"}); err != nil {
		t.Fatalf("CreateNotice legacy: %v", err)
	}
	if _, err := store.CreateArtifact(CreateArtifactRequest{
		Title: "Legacy Doc", RefType: RefInline, Content: "hello", FolderPath: "specs/v1",
	}); err != nil {
		t.Fatalf("CreateArtifact legacy: %v", err)
	}
	if _, err := store.UpdateUserPreferences(DefaultUserID, json.RawMessage(`{"theme":"sepia"}`), false); err != nil {
		t.Fatalf("UpdateUserPreferences legacy: %v", err)
	}

	// Claim legacy data for admin "usr_alice"
	if err := store.ClaimLegacyData("usr_alice"); err != nil {
		t.Fatalf("ClaimLegacyData: %v", err)
	}

	// Create data for "usr_bob" with identical folder name
	if _, err := store.CreateItem(CreateItemRequest{OwnerUserID: "usr_bob", Kind: KindAsk, Title: "Bob Ask"}); err != nil {
		t.Fatalf("CreateItem bob: %v", err)
	}
	if _, err := store.CreateArtifact(CreateArtifactRequest{
		OwnerUserID: "usr_bob", Title: "Bob Doc", RefType: RefInline, Content: "world", FolderPath: "specs/v1",
	}); err != nil {
		t.Fatalf("CreateArtifact bob: %v", err)
	}

	aliceItems := store.ListItems(ListFilter{OwnerUserID: "usr_alice"})
	bobItems := store.ListItems(ListFilter{OwnerUserID: "usr_bob"})
	if len(aliceItems) != 1 || aliceItems[0].ID != legacyItem.ID {
		t.Fatalf("alice should see only claimed legacy item, got %+v", aliceItems)
	}
	if len(bobItems) != 1 || bobItems[0].Title != "Bob Ask" {
		t.Fatalf("bob should see only bob item, got %+v", bobItems)
	}

	// Verify claimed preferences
	alicePref, err := store.GetUserPreferences("usr_alice")
	if err != nil || !alicePref.Exists {
		t.Fatalf("expected legacy default prefs cloned to usr_alice, got %+v err=%v", alicePref, err)
	}

	// Verify scoped folders don't collide and stay isolated
	aliceFolders := store.ListArtifactFoldersForUser("usr_alice")
	bobFolders := store.ListArtifactFoldersForUser("usr_bob")
	if len(aliceFolders) != 2 || len(bobFolders) != 2 {
		t.Fatalf("expected isolated specs & specs/v1 for both users, alice=%d bob=%d", len(aliceFolders), len(bobFolders))
	}

	// Verify EventBus isolates events and disconnects disabled user immediately
	chAlice, unsubAlice := store.Bus().SubscribeForUser("usr_alice", 4)
	defer unsubAlice()
	chBob, unsubBob := store.Bus().SubscribeForUser("usr_bob", 4)
	defer unsubBob()

	store.Bus().Publish(Event{
		Type: EventItemCreated,
		Item: &Item{ID: "it-test", OwnerUserID: "usr_alice", Title: "Only Alice"},
	})
	select {
	case ev := <-chAlice:
		if ev.Item == nil || ev.Item.ID != "it-test" {
			t.Fatalf("unexpected alice event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatalf("alice did not receive own event")
	}
	select {
	case ev := <-chBob:
		t.Fatalf("bob should NOT receive alice event, got %+v", ev)
	default:
	}

	store.Bus().DisconnectUser("usr_bob")
	if _, open := <-chBob; open {
		t.Fatalf("expected bob SSE channel to be closed after DisconnectUser")
	}
}
