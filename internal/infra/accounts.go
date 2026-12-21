package infra

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/krisdiano/ymbi-go/internal/domain"
)

// Never attach this database to the connection used by /api/sql/query.
type Accounts struct{ db *sqlx.DB }

func OpenAccounts(path, saltID string, seeds []domain.Credential) (*Accounts, error) {
	db, err := sqlx.Open("duckdb", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	a := &Accounts{db}
	if err = a.initialize(saltID, seeds); err != nil {
		db.Close()
		return nil, err
	}
	return a, nil
}

func (a *Accounts) Close() error { return a.db.Close() }

func (a *Accounts) initialize(saltID string, seeds []domain.Credential) error {
	tx, err := a.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var ready bool
	if err = tx.Get(&ready, "SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema='main' AND table_name='auth_accounts')"); err != nil {
		return err
	}
	if !ready {
		_, err = tx.Exec(`CREATE TABLE auth_accounts (
    username VARCHAR NOT NULL PRIMARY KEY CHECK (trim(username) <> '' AND lower(trim(username)) <> 'super' AND NOT regexp_matches(username, '[[:cntrl:]]')),
    role VARCHAR NOT NULL CHECK (role IN ('operator','viewer')),
    password_hash VARCHAR NOT NULL
  );
  CREATE TABLE auth_sessions(token_hash VARCHAR PRIMARY KEY, username VARCHAR NOT NULL, expires_at BIGINT NOT NULL);
  CREATE TABLE auth_settings(salt_id VARCHAR NOT NULL);`)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO auth_settings VALUES (?)", saltID); err != nil {
			return err
		}
		for _, v := range seeds {
			if _, err = tx.Exec("INSERT INTO auth_accounts VALUES (?,?,?)", v.Username, v.Role, v.Digest); err != nil {
				return err
			}
		}
	}
	var actual string
	if err = tx.Get(&actual, "SELECT salt_id FROM auth_settings"); err != nil {
		return err
	}
	if actual != saltID {
		return fmt.Errorf("auth.salt 与账号库不匹配，请恢复原配置")
	}
	return tx.Commit()
}

func (a *Accounts) List(ctx context.Context) ([]domain.Account, error) {
	items := []domain.Account{}
	err := a.db.SelectContext(ctx, &items, "SELECT username,role FROM auth_accounts ORDER BY username")
	return items, err
}

func (a *Accounts) Lookup(ctx context.Context, user string) (domain.Credential, error) {
	var v domain.Credential
	err := a.db.QueryRowContext(ctx, "SELECT username,role,password_hash FROM auth_accounts WHERE username=?", user).Scan(&v.Username, &v.Role, &v.Digest)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Credential{}, nil
	}
	return v, err
}

func (a *Accounts) Create(ctx context.Context, v domain.Credential) error {
	var name string
	err := a.db.QueryRowContext(ctx, "INSERT INTO auth_accounts VALUES (?,?,?) ON CONFLICT DO NOTHING RETURNING username", v.Username, v.Role, v.Digest).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Fail("ACCOUNT_EXISTS", "账号已存在。")
	}
	return err
}

func (a *Accounts) Reset(ctx context.Context, user, digest string) error {
	return a.changeAndRevoke(ctx, user, "UPDATE auth_accounts SET password_hash=? WHERE username=? RETURNING username", digest, user)
}

func (a *Accounts) Delete(ctx context.Context, user string) error {
	return a.changeAndRevoke(ctx, user, "DELETE FROM auth_accounts WHERE username=? RETURNING username", user)
}

func (a *Accounts) changeAndRevoke(ctx context.Context, user, statement string, args ...any) error {
	tx, err := a.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var name string
	err = tx.QueryRowContext(ctx, statement, args...).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Fail("ACCOUNT_NOT_FOUND", "账号不存在。")
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM auth_sessions WHERE username=?", user); err != nil {
		return err
	}
	return tx.Commit()
}

func (a *Accounts) Find(ctx context.Context, hash string, now int64) (domain.Session, error) {
	var v domain.Session
	err := a.db.QueryRowContext(ctx, `SELECT username,expires_at,coalesce(role,'') FROM auth_sessions LEFT JOIN auth_accounts USING(username)
 WHERE token_hash=? AND expires_at>?`, hash, now).Scan(&v.Username, &v.Expires, &v.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Session{}, nil
	}
	return v, err
}

func (a *Accounts) Replace(ctx context.Context, old, hash string, v domain.Session, now int64) error {
	tx, err := a.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM auth_sessions WHERE token_hash=? OR expires_at<=?", old, now); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO auth_sessions VALUES (?,?,?)", hash, v.Username, v.Expires); err != nil {
		return err
	}
	return tx.Commit()
}

func (a *Accounts) Logout(ctx context.Context, hash string) error {
	_, err := a.db.ExecContext(ctx, "DELETE FROM auth_sessions WHERE token_hash=?", hash)
	return err
}
