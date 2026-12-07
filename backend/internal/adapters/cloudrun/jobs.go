// Package cloudrun starts a Cloud Run job with the runtime service account.
// Used for the Reels media worker: it is started only when a video is
// waiting, so it costs nothing while idle (each job execution is billed for
// at least a minute, so a fixed schedule would not be free).
package cloudrun

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultMetadataURL = "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token"
	defaultEndpoint    = "https://run.googleapis.com"
)

// Job is one Cloud Run job, "projects/P/locations/L/jobs/J". The runtime
// account needs roles/run.invoker on it.
type Job struct {
	Name        string
	HTTP        *http.Client
	MetadataURL string // tests
	Endpoint    string // tests
}

// Start asks Cloud Run to run one execution of the job; it does not wait.
func (j Job) Start(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	client := j.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	metadata, endpoint := j.MetadataURL, j.Endpoint
	if metadata == "" {
		metadata = defaultMetadataURL
	}
	if endpoint == "" {
		endpoint = defaultEndpoint
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, metadata, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Metadata-Flavor", "Google")
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("cloudrun: metadata token: %w", err)
	}
	defer res.Body.Close()
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&tok) != nil || tok.AccessToken == "" {
		return fmt.Errorf("cloudrun: metadata token: HTTP %d", res.StatusCode)
	}

	run, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/v2/"+j.Name+":run", strings.NewReader("{}"))
	if err != nil {
		return err
	}
	run.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	run.Header.Set("Content-Type", "application/json")
	out, err := client.Do(run)
	if err != nil {
		return fmt.Errorf("cloudrun: run %s: %w", j.Name, err)
	}
	defer out.Body.Close()
	if out.StatusCode/100 != 2 {
		body, _ := io.ReadAll(io.LimitReader(out.Body, 300))
		return fmt.Errorf("cloudrun: run %s: HTTP %d: %s", j.Name, out.StatusCode, body)
	}
	return nil
}
