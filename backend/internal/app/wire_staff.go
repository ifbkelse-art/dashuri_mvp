package app

import (
	"encoding/base64"
	"log/slog"

	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/modules/staff"
	"dashuri/backend/internal/wiring"
)

// wireStaff builds Dashuri Admin sign-in. The authenticator secrets are
// sealed with STAFF_SECRET_KEY, or a subkey of PAYOUT_DATA_KEY.
func wireStaff(env wiring.Env) *staff.Service {
	d := staff.Deps{}
	key := env.Config.StaffSecretKey
	if key == "" {
		key = env.Config.PayoutDataKey
	}
	if key != "" {
		raw, err := base64.StdEncoding.DecodeString(key)
		if err == nil {
			d.Sealer, err = staff.NewSealer(raw)
		}
		if err != nil {
			slog.Error("staff: secret key unusable; admin sign-in disabled", "err", err)
		}
	}
	if env.Pool != nil {
		d.Repo = postgres.StaffRepo{Pool: env.Pool}
	}
	return staff.NewService(d)
}
