package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/krisdiano/ymbi-go/internal/domain"
)

type attempts struct {
	since time.Time
	count int
}

type Auth struct {
	Sessions    domain.Sessions
	Accounts    map[string]string
	TTL, Window time.Duration
	Max         int
	mu          sync.Mutex
	failures    map[string]attempts
}

func hash(v string) string { b := sha256.Sum256([]byte(v)); return hex.EncodeToString(b[:]) }
func equal(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

func (a *Auth) verify(ip, user, password string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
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
		return domain.Fail("RATE_LIMITED", "尝试过于频繁，请稍后重试。")
	}
	if !equal(a.Accounts[user], password) || password == "" {
		if v.count == 0 {
			v.since = now
		}
		v.count++
		a.failures[ip] = v
		return domain.Fail("INVALID_CREDENTIALS", "账号或密码错误。")
	}
	delete(a.failures, ip)
	return nil
}

func (a *Auth) Login(ctx context.Context, ip, user, password, old string) (domain.Session, string, error) {
	if err := a.verify(ip, user, password); err != nil {
		return domain.Session{}, "", err
	}
	var data [32]byte
	rand.Read(data[:])
	token := base64.RawURLEncoding.EncodeToString(data[:])
	now := time.Now()
	v := domain.Session{Username: user, Expires: now.Add(a.TTL).Unix(), CanWrite: user == "super"}
	return v, token, a.Sessions.Replace(ctx, hash(old), hash(token), v, now.Unix())
}

func (a *Auth) Session(ctx context.Context, token string) (domain.Session, error) {
	var v domain.Session
	if token != "" && len(token) <= 128 {
		var err error
		v, err = a.Sessions.Find(ctx, hash(token), time.Now().Unix())
		if err != nil {
			return v, err
		}
	}
	if _, ok := a.Accounts[v.Username]; !ok {
		return v, domain.Fail("UNAUTHENTICATED", "请先登录。")
	}
	v.CanWrite = v.Username == "super"
	return v, nil
}

func (a *Auth) Logout(ctx context.Context, token string) error {
	return a.Sessions.Logout(ctx, hash(token))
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
