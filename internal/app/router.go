package app

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"

	"github.com/krisdiano/ymbi-go/internal/config"
	"github.com/krisdiano/ymbi-go/internal/domain"
	"github.com/krisdiano/ymbi-go/internal/service"
)

type API struct {
	cfg  config.Config
	svc  *service.Service
	auth *service.Auth
	sql  service.SQL
}

type endpoint func(*gin.Context) (any, error)

func Router(cfg config.Config, svc *service.Service, auth *service.Auth, sql service.SQL) *gin.Engine {
	a := &API{cfg, svc, auth, sql}
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.RedirectTrailingSlash = false
	_ = r.SetTrustedProxies([]string{"127.0.0.1", "::1"})
	r.RemoteIPHeaders = []string{"X-Real-IP"}
	r.Use(gin.CustomRecovery(func(c *gin.Context, _ any) { reject(c, errors.New("unexpected panic")) }), a.guard)
	api := r.Group("/api")
	api.POST("/auth/login", handle(a.login))
	api.GET("/auth/session", handle(func(c *gin.Context) (any, error) { return c.MustGet("session"), nil }))
	api.POST("/auth/logout", handle(a.logout))
	api.GET("/accounts", handle(func(c *gin.Context) (any, error) {
		items, err := auth.Accounts.List(c.Request.Context())
		return gin.H{"items": items}, err
	}))
	api.POST("/accounts", handle(a.createAccount))
	api.POST("/accounts/reset-password", handle(a.resetPassword))
	api.POST("/accounts/delete", handle(a.deleteAccount))
	api.GET("/dimensions", handle(func(c *gin.Context) (any, error) { return svc.Dimensions(c.Request.Context()) }))
	api.GET("/overview", handle(func(c *gin.Context) (any, error) { return svc.Overview(c.Request.Context()) }))
	api.POST("/analysis/query", handle(a.analysis))
	api.POST("/trends/query", handle(a.trends))
	api.POST("/import", handle(a.upload))
	api.GET("/product-groups", handle(func(c *gin.Context) (any, error) { return svc.Groups(c.Request.Context()) }))
	api.POST("/product-groups", handle(a.saveGroup))
	api.POST("/product-groups/reorder", handle(a.reorderGroups))
	api.POST("/product-groups/:id/delete", handle(a.deleteGroup))
	api.GET("/targets", handle(a.targets))
	api.POST("/targets", handle(a.saveTargets))
	api.POST("/targets/import", handle(a.upload))
	api.POST("/targets/preview", handle(a.preview))
	api.POST("/targets/cleanup", handle(func(c *gin.Context) (any, error) {
		return svc.CleanOrphanTargets(c.Request.Context())
	}))
	api.POST("/sql/query", handle(a.query))
	return r
}

func handle(f endpoint) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, err := f(c)
		if err != nil {
			reject(c, err)
			return
		}
		if result == nil {
			c.Status(204)
			return
		}
		c.JSON(200, result)
	}
}

func reject(c *gin.Context, err error) {
	var e *domain.Error
	if !errors.As(err, &e) {
		slog.Error("request failed", "path", c.FullPath(), "err", err)
		e = domain.Fail("INTERNAL_ERROR", "服务暂时不可用，请稍后重试。")
	}
	status := map[string]int{
		"INTERNAL_ERROR":      500,
		"UNAUTHENTICATED":     401,
		"INVALID_CREDENTIALS": 401,
		"INVALID_SQL_TOKEN":   401,
		"SQL_QUERY_DISABLED":  503,
		"SQL_QUERY_TIMEOUT":   408,
		"FORBIDDEN":           403,
		"INVALID_ORIGIN":      403,
		"TARGET_MONTH_EXISTS": 409,
		"GROUP_LIST_CHANGED":  409,
		"ACCOUNT_EXISTS":      409,
		"ACCOUNT_NOT_FOUND":   404,
		"DATE_CONFLICT":       409,
		"FILE_TOO_LARGE":      413,
		"RATE_LIMITED":        429,
	}[e.Code]
	if status == 0 {
		status = 400
	}
	c.AbortWithStatusJSON(status, gin.H{"error": e})
}

const cookie = "bi_session"

func token(c *gin.Context) string { v, _ := c.Cookie(cookie); return v }
func (a *API) guard(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	path := c.FullPath()
	if path == "/api/sql/query" {
		return
	}
	if path != "/api/auth/login" {
		session, err := a.auth.Session(c.Request.Context(), token(c))
		if err != nil {
			reject(c, err)
			return
		}
		if !session.CanWrite && !readRoute(c.Request.Method, path) {
			reject(c, domain.Fail("FORBIDDEN", "当前账号为只读。"))
			return
		}
		c.Set("session", session)
	}
	if c.Request.Method == "POST" {
		origin := c.GetHeader("Origin")
		if c.GetHeader("X-BI-Request") != "1" || (origin != "" && !slices.Contains(a.cfg.Auth.Origins, origin)) {
			reject(c, domain.Fail("INVALID_ORIGIN", "请求来源校验失败。"))
			return
		}
	}
}

func readRoute(method, path string) bool {
	switch method {
	case http.MethodGet:
		switch path {
		case "/api/auth/session", "/api/accounts", "/api/dimensions", "/api/overview", "/api/product-groups", "/api/targets":
			return true
		}
	case http.MethodPost:
		switch path {
		case "/api/analysis/query", "/api/trends/query", "/api/targets/preview", "/api/auth/logout":
			return true
		}
	}
	return false
}

func (a *API) createAccount(c *gin.Context) (any, error) {
	var input struct{ Username, Password, Role string }
	if err := bind(c, &input, 4096); err != nil {
		return nil, err
	}
	return nil, a.auth.Create(c.Request.Context(), input.Username, input.Role, input.Password)
}

func (a *API) deleteAccount(c *gin.Context) (any, error) {
	var input struct{ Username string }
	if err := bind(c, &input, 4096); err != nil {
		return nil, err
	}
	return nil, a.auth.Delete(c.Request.Context(), input.Username)
}

func (a *API) resetPassword(c *gin.Context) (any, error) {
	var input struct{ Username, Password string }
	if err := bind(c, &input, 4096); err != nil {
		return nil, err
	}
	return nil, a.auth.Reset(c.Request.Context(), input.Username, input.Password)
}

func bind(c *gin.Context, v any, limit int64) error {
	d := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, limit))
	d.DisallowUnknownFields()
	if c.ContentType() != "application/json" || d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return domain.Invalid("请求格式无效，请检查 JSON。")
	}
	return nil
}

func (a *API) setCookie(c *gin.Context, v string, age int) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(cookie, v, age, "/", "", a.cfg.Auth.Secure, true)
}

func (a *API) login(c *gin.Context) (any, error) {
	var input struct{ Username, Password string }
	if err := bind(c, &input, 4096); err != nil {
		return nil, err
	}
	v, t, err := a.auth.Login(c.Request.Context(), c.ClientIP(), input.Username, input.Password, token(c))
	if err != nil {
		return nil, err
	}
	a.setCookie(c, t, int(a.cfg.Auth.TTL.Seconds()))
	return v, nil
}

func (a *API) logout(c *gin.Context) (any, error) {
	if err := a.auth.Logout(c.Request.Context(), token(c)); err != nil {
		return nil, err
	}
	a.setCookie(c, "", -1)
	return gin.H{"ok": true}, nil
}

func (a *API) query(c *gin.Context) (any, error) {
	var input struct{ Token, SQL string }
	if err := bind(c, &input, 65536); err != nil {
		return nil, err
	}
	return a.sql.Run(c.Request.Context(), input.Token, input.SQL)
}
