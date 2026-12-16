// Does:  Posts one encoded event to one webhook and reduces the answer to delivered, retry, final failure or disabled.
// Holds: An outcome holds only a fetch failure class; the URL, the secret, an error's text and the reply body never reach it.

package alert

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/fetch"
)

type outcome struct {
	failure    string
	retry      bool
	retryAfter time.Duration
	disable    bool
}

type webhook struct {
	url       string
	slack     bool
	key       []byte
	client    *http.Client
	userAgent string
}

func newWebhookClient() *http.Client {
	return &http.Client{
		Timeout: RequestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func newWebhook(cfg config.WebhookSink, client *http.Client, userAgent string) (*webhook, error) {
	w := &webhook{url: cfg.URL, slack: cfg.Format == "slack", client: client, userAgent: userAgent}
	if cfg.Secret == "" {
		return w, nil
	}
	encoded, ok := strings.CutPrefix(cfg.Secret, "whsec_")
	secret, err := base64.StdEncoding.DecodeString(encoded)
	if !ok || err != nil || len(secret) == 0 {
		return nil, fmt.Errorf("alerts.webhook[%q].secret: must be whsec_ followed by base64", cfg.Name)
	}
	w.key = secret
	return w, nil
}

func (w *webhook) deliver(ctx context.Context, msg message) outcome {
	body := msg.json
	if w.slack {
		body = msg.slack
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, bytes.NewReader(body))
	if err != nil {
		return outcome{failure: fetch.Classify(err)}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", w.userAgent)
	if w.key != nil {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		req.Header.Set("webhook-id", msg.id)
		req.Header.Set("webhook-timestamp", ts)
		req.Header.Set("webhook-signature", signature(w.key, msg.id, ts, body))
	}

	resp, err := w.client.Do(req)
	if err != nil {
		return outcome{failure: fetch.Classify(err), retry: true}
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, domain.MaxWebhookReplyBytes)) //nolint:errcheck // the status line already decided the outcome; the reply is read only so the connection can be reused

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return outcome{}
	}
	status := &fetch.StatusError{Code: resp.StatusCode, RetryAfter: fetch.ParseRetryAfter(resp.Header.Get("Retry-After"), time.Now())}
	return outcome{
		failure:    fetch.Classify(status),
		retry:      status.Code == http.StatusTooManyRequests || status.Code >= 500,
		retryAfter: status.RetryAfter,
		disable:    status.Code == http.StatusGone,
	}
}

// Why: Standard Webhooks 1.0.0 signs msg_id.timestamp.payload with HMAC-SHA256 keyed by the base64-decoded secret, sent as v1,<base64>.
func signature(key []byte, id, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, key)
	fmt.Fprintf(mac, "%s.%s.", id, timestamp)
	mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}
