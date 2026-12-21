package service

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/krisdiano/ymbi-go/internal/domain"
)

type attempts struct {
	since time.Time
	count int
}

type Auth struct {
	Accounts      domain.Accounts
	SuperPassword string
	Salt          string
	TTL, Window   time.Duration
	Max           int
	mu            sync.Mutex
	failures      map[string]attempts
}

func hash(v string) string { b := sha256.Sum256([]byte(v)); return hex.EncodeToString(b[:]) }
func equal(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

// PasswordDigest implements the configured BI account format. Session tokens use SHA-256.
func PasswordDigest(password, salt string) string {
	sum := md5.Sum([]byte(password + salt))
	return hex.EncodeToString(sum[:])
}

func (a *Auth) authenticate(ctx context.Context, user, password string) (string, bool, error) {
	if user == "super" {
		return "super", equal(a.SuperPassword, password), nil
	}
	account, err := a.Accounts.Lookup(ctx, user)
	if err != nil {
		return "", false, err
	}
	return account.Role, account.Role != "super" && equal(account.Digest, PasswordDigest(password, a.Salt)), nil
}

func (a *Auth) verify(ctx context.Context, ip, user, password string) (string, error) {
	if a.failures == nil {
		a.failures = map[string]attempts{}
	}
	now := time.Now()
	for key, v := range a.failures {
		if now.Sub(v.since) >= a.Window {
			delete(a.failures, key)
		}
	}
	v := a.failures[ip]
	if v.count >= a.Max {
		return "", domain.Fail("RATE_LIMITED", "尝试过于频繁，请稍后重试。")
	}
	role, valid, err := a.authenticate(ctx, user, password)
	if err != nil {
		return "", err
	}
	if !valid || password == "" {
		if v.count == 0 {
			v.since = now
		}
		v.count++
		a.failures[ip] = v
		return "", domain.Fail("INVALID_CREDENTIALS", "账号或密码错误。")
	}
	delete(a.failures, ip)
	return role, nil
}

func (a *Auth) Login(ctx context.Context, ip, user, password, old string) (domain.Session, string, error) {
	// Keep verification and session creation atomic with respect to password resets.
	a.mu.Lock()
	defer a.mu.Unlock()
	role, err := a.verify(ctx, ip, user, password)
	if err != nil {
		return domain.Session{}, "", err
	}
	var data [32]byte
	rand.Read(data[:])
	token := base64.RawURLEncoding.EncodeToString(data[:])
	now := time.Now()
	v := domain.Session{Username: user, Expires: now.Add(a.TTL).Unix(), Role: role}
	permissions(&v)
	return v, token, a.Accounts.Replace(ctx, hash(old), hash(token), v, now.Unix())
}

func (a *Auth) Session(ctx context.Context, token string) (domain.Session, error) {
	var v domain.Session
	if token != "" && len(token) <= 128 {
		var err error
		v, err = a.Accounts.Find(ctx, hash(token), time.Now().Unix())
		if err != nil {
			return v, err
		}
	}
	if v.Username == "super" {
		v.Role = "super"
	}
	if !permissions(&v) {
		return v, domain.Fail("UNAUTHENTICATED", "请先登录。")
	}
	return v, nil
}

func (a *Auth) Logout(ctx context.Context, token string) error {
	return a.Accounts.Logout(ctx, hash(token))
}

func permissions(v *domain.Session) bool {
	v.CanWrite = v.Username == "super" && v.Role == "super"
	v.CanRead = v.CanWrite || v.Role == "operator" || v.Role == "viewer"
	v.CanExport = v.CanWrite || v.Role == "operator"
	return v.CanRead
}

func validPassword(password string) error {
	if strings.TrimSpace(password) == "" || utf8.RuneCountInString(password) < 8 || utf8.RuneCountInString(password) > 128 {
		return domain.Invalid("密码需为 8 至 128 个字符，不能全为空格。")
	}
	return nil
}

func (a *Auth) Create(ctx context.Context, user, role, password string) error {
	user = strings.TrimSpace(user)
	if !manageable(user) || utf8.RuneCountInString(user) > 64 || strings.IndexFunc(user, unicode.IsControl) >= 0 {
		return domain.Invalid("请输入有效的非 super 账号，最多 64 个字符。")
	}
	if role != "viewer" && role != "operator" {
		return domain.Invalid("请选择 viewer 或 operator 角色。")
	}
	if err := validPassword(password); err != nil {
		return err
	}
	return a.Accounts.Create(ctx, domain.Credential{Account: domain.Account{Username: user, Role: role}, Digest: PasswordDigest(password, a.Salt)})
}

func manageable(user string) bool {
	return strings.TrimSpace(user) != "" && !strings.EqualFold(strings.TrimSpace(user), "super")
}

func (a *Auth) Delete(ctx context.Context, user string) error {
	if !manageable(user) {
		return domain.Invalid("请选择可管理的账号。")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.Accounts.Delete(ctx, user)
}

func (a *Auth) Reset(ctx context.Context, user, password string) error {
	if !manageable(user) {
		return domain.Invalid("请选择可管理的账号。")
	}
	if err := validPassword(password); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.Accounts.Reset(ctx, user, PasswordDigest(password, a.Salt))
}

type SQL struct {
	DB      domain.Querier
	Token   string
	Timeout time.Duration
	Max     int
}

func (s SQL) Run(ctx context.Context, token, query string) (domain.Result, error) {
	var result domain.Result
	if s.Token == "" {
		return result, domain.Fail("SQL_QUERY_DISABLED", "SQL查询接口未启用。")
	}
	if !equal(token, s.Token) {
		return result, domain.Fail("INVALID_SQL_TOKEN", "token错误")
	}
	if strings.TrimSpace(query) == "" || strings.ContainsRune(query, 0) {
		return result, domain.Invalid("SQL 无效。")
	}
	ctx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()
	result, err := s.DB.Query(ctx, query, s.Max)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return domain.Result{}, domain.Fail("SQL_QUERY_TIMEOUT", "SQL查询超时。")
	}
	if err != nil {
		return domain.Result{}, domain.Fail("SQL_EXECUTION_ERROR", "SQL执行失败："+err.Error())
	}
	return result, nil
}
