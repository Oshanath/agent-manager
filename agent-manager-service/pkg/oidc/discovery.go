// Copyright (c) 2026, WSO2 LLC. (https://www.wso2.com).
//
// WSO2 LLC. licenses this file to you under the Apache License,
// Version 2.0 (the "License"); you may not use this file except
// in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

// Package oidc fetches OpenID Connect discovery documents.
package oidc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/wso2/agent-manager/agent-manager-service/pkg/ssrf"
)

const (
	discoveryTimeout = 10 * time.Second
	wellKnownPath    = "/.well-known/openid-configuration"
	maxDiscoveryBody = 1 << 20 // 1 MiB
)

// Document holds the discovery document members the platform reads.
type Document struct {
	Issuer               string `json:"issuer"`
	JWKSURI              string `json:"jwks_uri"`
	TokenEndpoint        string `json:"token_endpoint"`
	RegistrationEndpoint string `json:"registration_endpoint"`
}

// Discover fetches and decodes the OpenID Connect discovery document for rawURL, which may be
// an issuer base URL or a full .well-known/openid-configuration URL. The fetch is SSRF-protected
// (the host must resolve to a public IP) unless allowPrivate is set, which is for local
// development only. Client-fixable failures (a bad or unreachable URL, or a malformed document)
// wrap ssrf.ErrInvalidURL so a controller can map them to HTTP 400.
func Discover(ctx context.Context, rawURL string, allowPrivate bool) (*Document, error) {
	discoveryURL, err := buildDiscoveryURL(rawURL)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: discoveryTimeout}
	if !allowPrivate {
		if err := ssrf.ValidateURL(ctx, discoveryURL); err != nil {
			// The resolver's own words can name internal DNS, so they are not passed on.
			return nil, fmt.Errorf("%w: the URL's host is not a public address", ssrf.ErrInvalidURL)
		}
		client = ssrf.NewClient(discoveryTimeout)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discoveryURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ssrf.ErrInvalidURL, err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		// Do not surface the raw error: it may leak internal probe results.
		return nil, fmt.Errorf("%w: could not reach the discovery endpoint", ssrf.ErrInvalidURL)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: discovery endpoint returned status %d", ssrf.ErrInvalidURL, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDiscoveryBody+1))
	if err != nil {
		return nil, fmt.Errorf("%w: could not read the discovery document", ssrf.ErrInvalidURL)
	}
	if len(body) > maxDiscoveryBody {
		return nil, fmt.Errorf("%w: discovery document is larger than %d bytes", ssrf.ErrInvalidURL, maxDiscoveryBody)
	}
	var doc Document
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("%w: discovery document is not valid JSON", ssrf.ErrInvalidURL)
	}
	return &doc, nil
}

// buildDiscoveryURL normalizes rawURL to an OIDC discovery URL: it returns the URL unchanged if it
// already targets the well-known path, otherwise it appends the standard suffix to the issuer.
func buildDiscoveryURL(rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", fmt.Errorf("%w: url is required", ssrf.ErrInvalidURL)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("%w: url must be an absolute http(s) URL", ssrf.ErrInvalidURL)
	}
	if strings.HasSuffix(strings.TrimRight(parsed.Path, "/"), wellKnownPath) {
		return trimmed, nil
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + wellKnownPath
	return parsed.String(), nil
}
