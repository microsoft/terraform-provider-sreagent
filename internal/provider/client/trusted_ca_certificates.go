// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

const trustedCACertificatesPath = "/api/v2/extendedAgent/workspace/trustedCaCertificates"

// TrustedCACertificate is one parsed CA certificate as the server returns it.
type TrustedCACertificate struct {
	Thumbprint string `json:"thumbprint"`
	Subject    string `json:"subject"`
	NotAfter   string `json:"notAfter"`
	PEM        string `json:"pem"`
}

// TrustedCAEntry holds the CA certificates that the agent trusts for one host pattern.
type TrustedCAEntry struct {
	HostPattern  string                 `json:"hostPattern"`
	Certificates []TrustedCACertificate `json:"certificates"`
	OwnershipFields
}

// trustedCARequest differs from TrustedCAEntry because the server takes PEM text and returns parsed certificates.
type trustedCARequest struct {
	HostPattern  string   `json:"hostPattern"`
	Certificates []string `json:"certificates"`
}

// GetTrustedCAEntry fetches the entry for one host pattern. The API only has a list route, so an entry that is
// missing from the list is reported as ErrNotFound.
func (c *Client) GetTrustedCAEntry(ctx context.Context, hostPattern string) (*TrustedCAEntry, error) {
	entry, _, err := c.getRawTrustedCAEntry(ctx, hostPattern)
	return entry, err
}

func (c *Client) getRawTrustedCAEntry(ctx context.Context, hostPattern string) (*TrustedCAEntry, json.RawMessage, error) {
	raw, err := c.doRaw(ctx, http.MethodGet, trustedCACertificatesPath, nil)
	if IsNotFound(err) {
		return nil, nil, fmt.Errorf("%w: GET %s returned HTTP 404", ErrRouteUnavailable, trustedCACertificatesPath)
	}
	if err != nil {
		return nil, nil, err
	}
	var list struct {
		Value    *[]json.RawMessage `json:"value"`
		NextLink string             `json:"nextLink"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &list); err != nil {
		return nil, nil, fmt.Errorf("decoding GET trusted CA certificates response: %w", err)
	}
	if list.Value == nil {
		return nil, nil, fmt.Errorf("decoding GET trusted CA certificates response: missing \"value\"")
	}
	for _, item := range *list.Value {
		entry, err := decodeTrustedCAEntry(item, http.MethodGet)
		if err != nil {
			return nil, nil, err
		}
		if strings.EqualFold(entry.HostPattern, hostPattern) {
			return entry, item, nil
		}
	}
	if list.NextLink != "" {
		return nil, nil, fmt.Errorf("cannot confirm that host pattern %q is absent from a partial trusted CA certificate list", hostPattern)
	}
	return nil, nil, fmt.Errorf("%w: trusted CA certificates for host pattern %q", ErrNotFound, hostPattern)
}

// CreateTrustedCAEntry adds an entry after confirming that the host pattern has none. Returns ErrAlreadyExists
// otherwise, because PUT would silently replace the other certificates.
func (c *Client) CreateTrustedCAEntry(ctx context.Context, hostPattern string, certificates []string) (*TrustedCAEntry, error) {
	if _, err := c.GetTrustedCAEntry(ctx, hostPattern); err == nil {
		return nil, fmt.Errorf("%w: trusted CA certificates for host pattern %q", ErrAlreadyExists, hostPattern)
	} else if !IsNotFound(err) {
		return nil, err
	}
	return c.putTrustedCAEntry(ctx, trustedCARequest{HostPattern: hostPattern, Certificates: certificates})
}

// UpdateTrustedCAEntry replaces the certificates of an entry and keeps unmodeled server keys.
func (c *Client) UpdateTrustedCAEntry(ctx context.Context, hostPattern string, certificates []string) (*TrustedCAEntry, error) {
	entry, existing, err := c.getRawTrustedCAEntry(ctx, hostPattern)
	if err != nil {
		return nil, err
	}
	if len(entry.Detail()) != 0 {
		return nil, fmt.Errorf("trusted CA certificates for %q are externally managed", hostPattern)
	}
	payload, err := mergeUnmodeledProperties(
		slices.Concat([]byte(`{"properties":`), existing, []byte(`}`)),
		trustedCARequest{HostPattern: hostPattern, Certificates: certificates},
	)
	if err != nil {
		return nil, fmt.Errorf("merging unmodeled trusted CA certificate fields: %w", err)
	}
	return c.putTrustedCAEntry(ctx, payload)
}

func (c *Client) putTrustedCAEntry(ctx context.Context, payload any) (*TrustedCAEntry, error) {
	raw, err := c.doRaw(ctx, http.MethodPut, trustedCACertificatesPath, payload)
	if err != nil {
		return nil, err
	}
	return decodeTrustedCAEntry(raw, http.MethodPut)
}

// DeleteTrustedCAEntry removes the entry for a host pattern. A missing entry is not an error.
func (c *Client) DeleteTrustedCAEntry(ctx context.Context, hostPattern string) error {
	entry, err := c.GetTrustedCAEntry(ctx, hostPattern)
	if IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entry.Detail()) != 0 {
		return fmt.Errorf("trusted CA certificates for %q are externally managed", hostPattern)
	}
	_, err = c.doRaw(ctx, http.MethodDelete, trustedCACertificatesPath+"?hostPattern="+url.QueryEscape(hostPattern), nil)
	if IsNotFound(err) {
		if _, checkErr := c.GetTrustedCAEntry(ctx, hostPattern); IsNotFound(checkErr) {
			return nil
		}
	}
	return err
}

func decodeTrustedCAEntry(raw []byte, method string) (*TrustedCAEntry, error) {
	var entry TrustedCAEntry
	if err := json.Unmarshal(bytes.TrimSpace(raw), &entry); err != nil {
		return nil, fmt.Errorf("decoding %s trusted CA certificates response: %w", method, err)
	}
	if entry.HostPattern == "" {
		return nil, fmt.Errorf("decoding %s trusted CA certificates response: missing \"hostPattern\"", method)
	}
	return &entry, nil
}
