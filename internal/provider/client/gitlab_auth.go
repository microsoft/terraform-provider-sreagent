// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

const gitLabAuthPath = "/api/v2/gitlab/auth"

// GitLabAuth describes the agent's gitlab.com credential. The API never returns the token.
type GitLabAuth struct {
	Configured    bool    `json:"configured"`
	AuthType      *string `json:"authType,omitempty"`
	IsHealthy     *bool   `json:"isHealthy,omitempty"`
	LastError     *string `json:"lastError,omitempty"`
	LastCheckedAt *string `json:"lastCheckedAt,omitempty"`
	ExpiresOn     *string `json:"expiresOn,omitempty"`
	OwnershipFields
}

// A failed credential request can echo the token in the response body.
func gitLabAuthError(err error) error {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return err
	}
	safe := *apiErr
	safe.Body = ""
	safe.URL = gitLabAuthPath
	return &safe
}

// GetGitLabAuth fetches the credential status. An agent without a credential returns Configured false.
func (c *Client) GetGitLabAuth(ctx context.Context) (*GitLabAuth, error) {
	// Only an explicit false permits creation or removal from Terraform state.
	var status struct {
		GitLabAuth
		Configured *bool `json:"configured"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, gitLabAuthPath, nil, &status); err != nil {
		return nil, gitLabAuthError(err)
	}
	if status.Configured == nil {
		return nil, fmt.Errorf("GET %s: expected a boolean configured field", gitLabAuthPath)
	}
	status.GitLabAuth.Configured = *status.Configured
	return &status.GitLabAuth, nil
}

// CreateGitLabAuth stores a token, and returns ErrAlreadyExists when the agent already has one.
func (c *Client) CreateGitLabAuth(ctx context.Context, pat string) (*GitLabAuth, error) {
	existing, err := c.GetGitLabAuth(ctx)
	if err != nil {
		return nil, err
	}
	if existing.Configured {
		return nil, fmt.Errorf("%w: GitLab auth", ErrAlreadyExists)
	}
	return c.PutGitLabAuth(ctx, pat)
}

// PutGitLabAuth validates and stores a token, then returns the refreshed status.
func (c *Client) PutGitLabAuth(ctx context.Context, pat string) (*GitLabAuth, error) {
	body := struct {
		PAT string `json:"pat"`
	}{PAT: pat}
	if err := c.DoJSON(ctx, http.MethodPut, gitLabAuthPath, body, nil); err != nil {
		return nil, gitLabAuthError(err)
	}
	auth, err := c.GetGitLabAuth(ctx)
	if err != nil {
		return nil, err
	}
	if !auth.Configured {
		return nil, fmt.Errorf("the server accepted the GitLab token but reports no stored credential")
	}
	return auth, nil
}

// DeleteGitLabAuth removes the stored token. A missing credential is not an error.
func (c *Client) DeleteGitLabAuth(ctx context.Context) error {
	if err := c.DoJSON(ctx, http.MethodDelete, gitLabAuthPath, nil, nil); err != nil && !IsNotFound(err) {
		return gitLabAuthError(err)
	}
	// A stopped agent can return an empty 404 even when the credential still exists.
	auth, err := c.GetGitLabAuth(ctx)
	if err != nil {
		return err
	}
	if auth.Configured {
		return fmt.Errorf("the agent still reports a GitLab credential after deletion")
	}
	return nil
}
