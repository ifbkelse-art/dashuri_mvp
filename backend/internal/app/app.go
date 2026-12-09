// Package app is the composition root: it builds every module with its
// dependencies and mounts them on one router (modular monolith, ADR-003).
// Each module is constructed in its own wire_<module>.go file.
package app

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/adapters/supabase"
	"dashuri/backend/internal/modules/accounts"
	"dashuri/backend/internal/modules/admin"
	"dashuri/backend/internal/modules/calls"
	"dashuri/backend/internal/modules/chat"
	"dashuri/backend/internal/modules/discovery"
	"dashuri/backend/internal/modules/economy"
	"dashuri/backend/internal/modules/hosts"
	"dashuri/backend/internal/modules/levels"
	"dashuri/backend/internal/modules/moderation"
	"dashuri/backend/internal/modules/notifications"
	"dashuri/backend/internal/modules/payouts"
	"dashuri/backend/internal/modules/purchases"
	"dashuri/backend/internal/modules/safety"
	"dashuri/backend/internal/modules/staff"
	"dashuri/backend/internal/modules/wallet"
	"dashuri/backend/internal/platform/auth"
	"dashuri/backend/internal/platform/clock"
	"dashuri/backend/internal/platform/config"
	"dashuri/backend/internal/platform/db"
	"dashuri/backend/internal/platform/httpx"
	"dashuri/backend/internal/platform/ratelimit"
	"dashuri/backend/internal/platform/routing"
	"dashuri/backend/internal/wiring"
)

// New builds the HTTP handler. pool may be nil in development without a database.
func New(cfg config.Config, pool *pgxpool.Pool) http.Handler {
	rules := economy.Founder()
	rules.WithdrawalFeeBps = cfg.PayoutFeeBps
	env := wiring.Env{
		Config:   cfg,
		Pool:     pool,
		Tx:       db.TxManager{Pool: pool},
		Rules:    rules,
		Clock:    clock.System{},
		Realtime: supabase.Publisher{BaseURL: cfg.SupabaseURL, APIKey: cfg.RealtimeAPIKey},
		HTTP:     &http.Client{Timeout: 15 * time.Second},
	}
	verifier := &auth.JWKSVerifier{
		JWKSURL: cfg.SupabaseJWKSURL, Issuer: cfg.SupabaseIssuer, Audience: "authenticated",
		DevHS256Secret: cfg.SupabaseDevJWTSecret,
	}
	limiter := ratelimit.NewTokenBucket(5, 20)
	// Dashuri Admin (8 Dec 2026): /v1/admin/* takes staff sessions only;
	// every other route takes app sessions only.
	staffSvc := wireStaff(env)
	authMW := staff.Gate(auth.Middleware(verifier, postgres.RoleSource{Pool: pool}), staffSvc.Middleware)
	limitedMW := staff.Gate(auth.MiddlewareAllowingSuspended(verifier, postgres.RoleSource{Pool: pool}), staffSvc.Middleware)

	stack := routing.Stack{
		User: func(h http.HandlerFunc) http.Handler {
			return authMW(ratelimit.PerUser(limiter, h))
		},
		UserAllowingSuspended: func(h http.HandlerFunc) http.Handler {
			return limitedMW(ratelimit.PerUser(limiter, h))
		},
		Webhook:     func(h http.HandlerFunc) http.Handler { return h },
		Idempotency: postgres.IdempotencyStore{Pool: pool},
	}

	mux := http.NewServeMux()
	accounts.Routes(mux, wireAccounts(env), stack)
	levels.Routes(mux, wireLevels(env), stack)
	discovery.Routes(mux, wireDiscovery(env), stack)
	hosts.Routes(mux, wireHosts(env), stack)
	payouts.Routes(mux, wirePayouts(env), stack)
	calls.Routes(mux, wireCalls(env), stack)
	chat.Routes(mux, wireChat(env), stack)
	wallet.Routes(mux, wireWallet(env), stack)
	purchases.Routes(mux, wirePurchases(env), stack)
	safety.Routes(mux, wireSafety(env), stack)
	notifications.Routes(mux, wireNotifications(env), stack)
	mod := wireModeration(env)
	moderation.Routes(mux, mod, stack)
	moderation.StrikeRoutes(mux, mod, stack)
	admin.Routes(mux, wireAdmin(env), stack)
	// 10 sign-in requests per IP, then one every 6 s.
	staff.Routes(mux, staffSvc, stack, ratelimit.NewTokenBucket(1.0/6, 10))
	// MVP modules added after the foundation scaffold are mounted below.
	mountMVPModules(mux, env, stack)

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if pool == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := pool.Ping(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	return httpx.Chain(mux, httpx.Recover, httpx.CORS(cfg.AdminOrigins), httpx.WithRequestID, httpx.AccessLog)
}
