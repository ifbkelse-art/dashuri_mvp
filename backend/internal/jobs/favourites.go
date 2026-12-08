package jobs

import (
	"context"
	"log/slog"

	"dashuri/backend/internal/app"
	"dashuri/backend/internal/wiring"
)

func init() {
	Register(Job{
		Name: "favourite-online-alerts", Schedule: "every 1 min",
		Doc: "Pushes \"someone you saved is online\" when a saved host starts an online session (once per host per customer every 6 h).",
		Run: func(ctx context.Context, env wiring.Env) error {
			if env.Pool == nil {
				return nil
			}
			n, err := app.SendFavouriteOnlineAlerts(ctx, env)
			if n > 0 {
				slog.InfoContext(ctx, "favourite online alerts sent", "count", n)
			}
			return err
		},
	})
}
