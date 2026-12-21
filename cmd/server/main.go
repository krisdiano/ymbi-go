package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/krisdiano/ymbi-go/internal/app"
	"github.com/krisdiano/ymbi-go/internal/config"
	"github.com/krisdiano/ymbi-go/internal/domain"
	"github.com/krisdiano/ymbi-go/internal/infra"
	"github.com/krisdiano/ymbi-go/internal/service"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server failed", "err", err)
		os.Exit(1)
	}
}

func run() error {
	file := flag.String("config", "configs/config.yaml", "YAML configuration")
	check := flag.Bool("check-config", false, "validate configuration without opening DuckDB")
	port := flag.Bool("print-port", false, "print configured port without opening DuckDB")
	flag.Parse()
	c, accounts, err := config.Load(*file)
	if err != nil {
		return err
	}
	zone, err := time.LoadLocation(c.Query.Zone)
	if err != nil {
		return err
	}
	if *port {
		fmt.Println(c.Server.Port)
		return nil
	}
	if *check {
		fmt.Println("configuration OK")
		return nil
	}
	opts := &slog.HandlerOptions{Level: c.Log.Level}
	var handler slog.Handler = slog.NewJSONHandler(os.Stdout, opts)
	if c.Log.Format == "text" {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}
	slog.SetDefault(slog.New(handler))
	db, err := infra.Open(c.Database.Path, c.Cache.TTL, c.Import.Batch)
	if err != nil {
		return err
	}
	defer db.Close()
	var superPassword string
	var seeds []domain.Credential
	for _, a := range accounts {
		if a.Username == "super" {
			superPassword = a.Password
			continue
		}
		seeds = append(seeds, domain.Credential{Account: domain.Account{Username: a.Username, Role: a.Role}, Digest: service.PasswordDigest(a.Password, c.Auth.Salt)})
	}
	users, err := infra.OpenAccounts(c.AuthPath(), fmt.Sprintf("%x", sha256.Sum256([]byte(c.Auth.Salt))), seeds)
	if err != nil {
		return err
	}
	defer users.Close()
	auth := &service.Auth{Accounts: users, SuperPassword: superPassword, Salt: c.Auth.Salt, TTL: c.Auth.TTL, Max: c.Auth.Max, Window: c.Auth.Window}
	query := service.SQL{DB: db, Timeout: c.SQL.Timeout, Max: c.SQL.Rows}
	if c.SQL.Enabled {
		query.Token = c.SQL.Token
	}
	svc := &service.Service{Store: db, Location: zone}
	if err = svc.InitializeTargetCatalogs(context.Background()); err != nil {
		return err
	}
	router := app.Router(c, svc, auth, query)
	server := &http.Server{Addr: net.JoinHostPort(c.Server.Host, strconv.Itoa(c.Server.Port)), Handler: router, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: c.Server.Read, WriteTimeout: c.Server.Write}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { slog.Info("listening", "addr", server.Addr); done <- server.ListenAndServe() }()
	select {
	case err = <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), c.Server.Shutdown)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}
