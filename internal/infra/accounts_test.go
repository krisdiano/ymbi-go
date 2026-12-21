package infra

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/krisdiano/ymbi-go/internal/domain"
)

func TestAccountConstraints(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.duckdb")
	seed := domain.Credential{Account: domain.Account{Username: "operator", Role: "operator"}, Digest: "first"}
	a, err := OpenAccounts(path, "salt-id", []domain.Credential{seed})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, username := range []any{nil, "operator", "super", " Super ", "SUPER", "\tsuper", ""} {
		_, err = a.db.Exec("INSERT INTO auth_accounts(username,role,password_hash) VALUES (?, 'viewer','different')", username)
		if err == nil {
			t.Fatalf("database accepted username %v", username)
		}
	}
	for _, role := range []any{nil, "super", "admin", "SUPER"} {
		if _, err = a.db.Exec("INSERT INTO auth_accounts VALUES ('fake',?,'different')", role); err == nil {
			t.Fatalf("database accepted role %v", role)
		}
	}
	if err = a.Reset(context.Background(), "operator", "changed"); err != nil {
		t.Fatal(err)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	if other, err := OpenAccounts(path, "wrong", nil); err == nil {
		other.Close()
		t.Fatal("accepted changed salt")
	}
	reopened, err := OpenAccounts(path, "salt-id", []domain.Credential{seed})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := reopened.Lookup(context.Background(), "operator")
	if err != nil || got.Digest != "changed" || got.Role != "operator" {
		t.Fatal("changed password did not persist", err)
	}
	if err = reopened.Delete(context.Background(), seed.Username); err != nil {
		t.Fatal(err)
	}
	if err = reopened.Close(); err != nil {
		t.Fatal(err)
	}
	after, err := OpenAccounts(path, "salt-id", []domain.Credential{seed})
	if err != nil {
		t.Fatal(err)
	}
	defer after.Close()
	items, err := after.List(context.Background())
	if err != nil || len(items) != 0 {
		t.Fatal("deleted bootstrap account restored", err)
	}
}
