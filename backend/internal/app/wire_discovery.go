package app

import (
	"context"

	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/modules/discovery"
	"dashuri/backend/internal/modules/notifications"
	"dashuri/backend/internal/wiring"
)

// wireDiscovery builds the discovery module from shared infrastructure.
func wireDiscovery(env wiring.Env) *discovery.Service {
	d := discovery.Deps{Photos: profilePhotoStorage(env), Rules: env.Rules, Clock: env.Clock,
		VerifiedBoostXP: env.Config.DiscoveryVerifiedBoostXP}
	if env.Config.ArrivalPhotosEnabled {
		d.ArrivalPhotos = arrivalPhotoStorage(env)
	}
	if env.Pool != nil {
		d.Repo = postgres.DiscoveryRepo{Pool: env.Pool, ArrivalPhotos: env.Config.ArrivalPhotosEnabled,
			UnverifiedCallLimit: env.Config.UnverifiedHostCallLimit}
	}
	return discovery.NewService(d)
}

// SendFavouriteOnlineAlerts pushes "someone you saved is online" for hosts
// whose online session just started (job favourite-online-alerts). Like the
// chat push, the push carries no name: it is shown on the lock screen.
func SendFavouriteOnlineAlerts(ctx context.Context, env wiring.Env) (int, error) {
	notifier := wireNotifier(env)
	return wireDiscovery(env).SendFavouriteAlerts(ctx, 200, func(ctx context.Context, a discovery.FavouriteAlert) {
		notifier.PushOnly(ctx, a.CustomerID, notifications.Push{
			Kind: "favourite_online", Title: "Someone you saved is online",
			Body: "Open Dashuri to call before they get busy.",
			Data: map[string]string{"host_id": a.HostID},
			// One alert per host on the device: a newer one replaces it.
			Group: "favourite-" + a.HostID,
		})
	})
}
