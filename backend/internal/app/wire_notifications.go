package app

import (
	"dashuri/backend/internal/adapters/fcm"
	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/modules/notifications"
	"dashuri/backend/internal/wiring"
)

// pushSender is FCM HTTP v1: with FCM_CREDENTIALS=metadata it uses the Cloud
// Run runtime service account, otherwise the GOOGLE_APPLICATION_CREDENTIALS
// key file; with neither, a sender that logs at debug level and skips.
func pushSender(env wiring.Env) notifications.PushSender {
	creds := env.Config.GoogleCredentialsFile
	if env.Config.FCMCredentials == fcm.Metadata {
		creds = fcm.Metadata
	}
	return fcm.New(env.Config.FCMProjectID, creds, env.HTTP)
}

// wireNotifier builds the reusable Notifier (inbox + notification.created +
// push). Other modules use it through a port they declare; wire it here.
func wireNotifier(env wiring.Env) notifications.Notifier {
	n := notifications.Notifier{Push: pushSender(env), Realtime: env.Realtime}
	if env.Pool != nil {
		n.Repo = postgres.NotificationsRepo{Pool: env.Pool}
	}
	return n
}

// wireNotifications builds the notifications module from shared infrastructure.
func wireNotifications(env wiring.Env) *notifications.Service {
	d := notifications.Deps{Push: pushSender(env)}
	if env.Pool != nil {
		d.Repo = postgres.NotificationsRepo{Pool: env.Pool}
	}
	return notifications.NewService(d)
}
