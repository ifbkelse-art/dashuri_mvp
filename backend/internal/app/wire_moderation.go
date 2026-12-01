package app

import (
	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/adapters/sightengine"
	"dashuri/backend/internal/adapters/streammod"
	"dashuri/backend/internal/modules/moderation"
	"dashuri/backend/internal/wiring"
)

// wireModeration builds the moderation module from shared infrastructure.
func wireModeration(env wiring.Env) *moderation.Service { return BuildModeration(env) }

// BuildModeration builds the moderation service (also used by jobs).
// MODERATION_PROVIDER picks the frame classifier: Stream AI Moderation
// (stream) or Sightengine. Without its credentials the classifier is nil, so
// frames return 503 moderation_not_configured while MODERATION_ENABLED.
func BuildModeration(env wiring.Env) *moderation.Service {
	d := moderation.Deps{
		Enabled:    env.Config.ModerationEnabled,
		Classifier: frameClassifier(env),
		Clock:      env.Clock,
		Calls:      BuildCalls(env),
		Threshold:  moderation.DefaultFlagThreshold,
	}
	if env.Pool != nil {
		d.Repo = postgres.ModerationRepo{Pool: env.Pool, Tx: env.Tx}
		d.Strikes = postgres.StrikesRepo{Pool: env.Pool, Tx: env.Tx}
		if screen := textScreen(env); screen != nil {
			d.OnTermsChanged = screen.invalidate
		}
	}
	return moderation.NewService(d)
}

func frameClassifier(env wiring.Env) moderation.NudityClassifier {
	if env.Config.ModerationProvider == "stream" {
		return streammod.New(env.Config.StreamAPIKey, env.Config.StreamAPISecret, env.Config.StreamModerationConfig, env.HTTP)
	}
	return sightengine.New(env.Config.SightengineUser, env.Config.SightengineSecret, env.HTTP)
}
