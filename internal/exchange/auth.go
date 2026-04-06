package exchange

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (api *CoinDCXAPI) signJSONBody(jsonBody string) string {
	mac := hmac.New(sha256.New, []byte(api.apiSecret))
	mac.Write([]byte(jsonBody))
	return hex.EncodeToString(mac.Sum(nil))
}

func (api *CoinDCXAPI) doAuthedJSON(ctx context.Context, method, endpoint string, body map[string]interface{}) (*http.Response, string, error) {
	// Mirrors Python _make_request(authenticated=True):
	// - inject timestamp (ms)
	// - json.dumps(separators=(",",":")) => Go json.Marshal (no spaces)
	// - sign the JSON string
	// - send request with body bytes (content/json_body)
	body["timestamp"] = int64(time.Now().UnixMilli())

	jsonBytes, err := json.Marshal(body)
	if err != nil {
		return nil, "", fmt.Errorf("marshal body: %w", err)
	}
	jsonBody := string(jsonBytes)
	sig := api.signJSONBody(jsonBody)

	url := fmt.Sprintf("%s%s", api.baseURL, endpoint)
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(jsonBody))
	if err != nil {
		return nil, "", fmt.Errorf("new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-AUTH-APIKEY", api.apiKey)
	req.Header.Set("X-AUTH-SIGNATURE", sig)

	resp, err := api.client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("request failed: %w", err)
	}
	return resp, jsonBody, nil
}
