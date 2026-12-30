// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const knowledgeFilesBasePath = "/api/v2/extendedAgent/connectors"

// KnowledgeFileConnectorType is the properties.dataConnectorType value of an uploaded knowledge file.
const KnowledgeFileConnectorType = "KnowledgeFile"

// ErrKnowledgeFileTypeMismatch is returned when a connector exists under the requested name
// but its properties.dataConnectorType is not KnowledgeFile.
var ErrKnowledgeFileTypeMismatch = errors.New("SRE Agent connector is not a knowledge file")

// IsKnowledgeFileTypeMismatch reports whether err indicates a non-KnowledgeFile connector.
func IsKnowledgeFileTypeMismatch(err error) bool {
	return errors.Is(err, ErrKnowledgeFileTypeMismatch)
}

// IsKnowledgeFileConnectorType reports whether dataConnectorType identifies a KnowledgeFile connector.
func IsKnowledgeFileConnectorType(dataConnectorType string) bool {
	return strings.EqualFold(dataConnectorType, KnowledgeFileConnectorType)
}

// KnowledgeFileEnvelope represents a KnowledgeFile connector envelope on the SRE Agent data plane.
type KnowledgeFileEnvelope = ExtensionEnvelope[KnowledgeFileProperties]

// KnowledgeFileExtendedProperties holds the uploaded file payload and server-recorded file metadata.
// FileContent is write-only; the server never returns it. It is always sent, even when empty,
// because a PUT without fileContent keeps the previously stored bytes. Description is always sent
// for the same reason: only an empty string clears it.
type KnowledgeFileExtendedProperties struct {
	FileName         string `json:"fileName,omitempty"`
	DisplayName      string `json:"displayName,omitempty"`
	Description      string `json:"description"`
	ContentType      string `json:"contentType,omitempty"`
	FileContent      string `json:"fileContent"`
	FileSize         *int64 `json:"fileSize,omitempty"`
	CreatedAt        string `json:"createdAt,omitempty"`
	LastModifiedAt   string `json:"lastModifiedAt,omitempty"`
	MetadataFileName string `json:"metadata.filename,omitempty"`
}

// KnowledgeFileProperties holds the connector type, file payload, and optional ownership markers of a knowledge file.
type KnowledgeFileProperties struct {
	DataConnectorType  string                          `json:"dataConnectorType"`
	ExtendedProperties KnowledgeFileExtendedProperties `json:"extendedProperties"`
	OwnershipFields
}

func connectorTypeFromRaw(name string, raw []byte) (string, error) {
	var existing struct {
		Properties struct {
			DataConnectorType string `json:"dataConnectorType"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &existing); err != nil {
		return "", fmt.Errorf("decoding existing connector type for %q: %w", name, err)
	}
	return existing.Properties.DataConnectorType, nil
}

func knowledgeFileTypeMismatch(name, dataConnectorType string) error {
	return fmt.Errorf("%w: connector %q has dataConnectorType %q, expected %q", ErrKnowledgeFileTypeMismatch, name, dataConnectorType, KnowledgeFileConnectorType)
}

func (c *Client) knowledgeFiles() extensionClient[KnowledgeFileProperties] {
	return extensionClient[KnowledgeFileProperties]{
		c:        c,
		basePath: knowledgeFilesBasePath,
		wireType: "KnowledgeItem",
		noun:     "knowledge file",
		plural:   "connectors",
		normalize: func(p KnowledgeFileProperties) KnowledgeFileProperties {
			p.DataConnectorType = KnowledgeFileConnectorType
			return p
		},
		validateExisting: func(name string, rawExisting []byte, _ KnowledgeFileProperties) error {
			existingType, err := connectorTypeFromRaw(name, rawExisting)
			if err != nil {
				return err
			}
			if !IsKnowledgeFileConnectorType(existingType) {
				return knowledgeFileTypeMismatch(name, existingType)
			}
			return nil
		},
	}
}

// ListKnowledgeFiles returns only the KnowledgeFile connectors configured on the SRE Agent instance.
func (c *Client) ListKnowledgeFiles(ctx context.Context) ([]KnowledgeFileEnvelope, error) {
	all, err := c.knowledgeFiles().List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]KnowledgeFileEnvelope, 0, len(all))
	for _, item := range all {
		if IsKnowledgeFileConnectorType(item.Properties.DataConnectorType) {
			out = append(out, item)
		}
	}
	return out, nil
}

// GetKnowledgeFile fetches a single connector by name and returns ErrKnowledgeFileTypeMismatch
// when it exists but is not a KnowledgeFile connector. Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetKnowledgeFile(ctx context.Context, name string) (*KnowledgeFileEnvelope, error) {
	env, err := c.knowledgeFiles().Get(ctx, name)
	if err != nil {
		return nil, err
	}
	if !IsKnowledgeFileConnectorType(env.Properties.DataConnectorType) {
		return nil, knowledgeFileTypeMismatch(name, env.Properties.DataConnectorType)
	}
	return env, nil
}

// CreateKnowledgeFile uploads a new knowledge file after a pre-flight GET returns 404.
// Returns ErrAlreadyExists if any connector already uses the name.
func (c *Client) CreateKnowledgeFile(ctx context.Context, name string, props KnowledgeFileProperties) (*KnowledgeFileEnvelope, error) {
	return c.knowledgeFiles().Create(ctx, name, props)
}

// UpdateKnowledgeFile re-uploads a knowledge file via PUT while preserving unmodeled server properties.
// Returns ErrKnowledgeFileTypeMismatch without a PUT when the existing connector is not a KnowledgeFile.
func (c *Client) UpdateKnowledgeFile(ctx context.Context, name string, props KnowledgeFileProperties) (*KnowledgeFileEnvelope, error) {
	return c.knowledgeFiles().Update(ctx, name, props)
}

// DeleteKnowledgeFile removes a knowledge file by name. HTTP 404 Not Found is treated as idempotent success.
// Check the current type and ownership before deleting, including during replacement.
func (c *Client) DeleteKnowledgeFile(ctx context.Context, name string) error {
	existing, err := c.GetKnowledgeFile(ctx, name)
	if err != nil {
		if IsNotFound(err) {
			return nil
		}
		return err
	}
	if len(existing.Properties.Detail()) != 0 {
		return fmt.Errorf("knowledge file %q is now externally managed; refresh the plan before retrying", name)
	}
	return c.knowledgeFiles().Delete(ctx, name)
}
