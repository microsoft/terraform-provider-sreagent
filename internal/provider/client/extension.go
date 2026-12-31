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
	"reflect"
	"strings"
	"sync"
)

const maxExtensionListPages = 100

var modeledKeysCache sync.Map // map[reflect.Type]map[string]struct{}

// unmodeledExcludedKeys are read-only or ownership keys that Update must never copy forward
// from an existing GET response into an outgoing PUT payload.
var unmodeledExcludedKeys = map[string]struct{}{
	"sourceplugininstallation": {},
	"workspacepath":            {},
	"sourcecoderepo":           {},
	"isbuiltin":                {},
	"issystem":                 {},
	"createdat":                {},
	"updatedat":                {},
	"etag":                     {},
}

// ExtensionEnvelope represents a named resource envelope on the SRE Agent data plane.
type ExtensionEnvelope[P any] struct {
	Name       string `json:"name"`
	Type       string `json:"type,omitempty"`
	Properties P      `json:"properties"`
}

type rawExtensionEnvelope struct {
	Name       string                     `json:"name"`
	Type       string                     `json:"type,omitempty"`
	Properties map[string]json.RawMessage `json:"properties"`
}

// OwnershipFields holds optional read-only server metadata indicating external ownership.
type OwnershipFields struct {
	SourcePluginInstallation string `json:"sourcePluginInstallation,omitempty"`
	WorkspacePath            string `json:"workspacePath,omitempty"`
	SourceCodeRepo           string `json:"sourceCodeRepo,omitempty"`
}

// Detail returns human-readable key=value markers for any populated ownership fields.
func (o OwnershipFields) Detail() []string {
	var reasons []string
	if plugin := strings.TrimSpace(o.SourcePluginInstallation); plugin != "" {
		reasons = append(reasons, fmt.Sprintf("sourcePluginInstallation=%q", plugin))
	}
	if ws := strings.TrimSpace(o.WorkspacePath); ws != "" {
		reasons = append(reasons, fmt.Sprintf("workspacePath=%q", ws))
	}
	if repo := strings.TrimSpace(o.SourceCodeRepo); repo != "" {
		reasons = append(reasons, fmt.Sprintf("sourceCodeRepo=%q", repo))
	}
	return reasons
}

type extensionClient[P any] struct {
	c                *Client
	basePath         string
	wireType         string
	noun             string
	plural           string
	refetchAfterPut  bool
	requireExisting  bool // Update must not upsert or bypass validation on an empty GET.
	normalize        func(P) P
	validateExisting func(name string, rawExisting []byte, normalized P) error
	modeledKeys      func(P) map[string]struct{}
	mergeExisting    func(rawExisting []byte, outProps map[string]json.RawMessage) error
}

func validateExtensionPathSegment(name, noun string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("%s name is required", noun)
	}
	if name == "." || name == ".." || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("%s name %q must not contain path separators or traversal segments", noun, name)
	}
	return nil
}

func (e extensionClient[P]) itemPath(name string) (string, error) {
	if err := validateExtensionPathSegment(name, e.noun); err != nil {
		return "", err
	}
	return e.basePath + "/" + url.PathEscape(name), nil
}

func (e extensionClient[P]) List(ctx context.Context) ([]ExtensionEnvelope[P], error) {
	currentURL := e.c.endpoint + e.basePath
	seen := make(map[string]struct{})
	all := make([]ExtensionEnvelope[P], 0)

	for page := 0; page < maxExtensionListPages; page++ {
		if _, visited := seen[currentURL]; visited {
			return nil, fmt.Errorf("%s list pagination loop detected at %q", e.plural, currentURL)
		}
		seen[currentURL] = struct{}{}

		raw, err := e.c.doRawURL(ctx, http.MethodGet, currentURL, nil)
		if err != nil {
			return nil, err
		}

		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			return all, nil
		}

		if trimmed[0] == '[' {
			var items []ExtensionEnvelope[P]
			if err := json.Unmarshal(trimmed, &items); err != nil {
				return nil, fmt.Errorf("decoding %s list array: %w", e.plural, err)
			}
			all = append(all, items...)
			return all, nil
		}

		var rawObj map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &rawObj); err != nil {
			return nil, fmt.Errorf("decoding %s list envelope: %w", e.plural, err)
		}

		rawItems, hasValue := rawObj["value"]
		if !hasValue {
			rawItems, hasValue = rawObj["values"]
		}
		if !hasValue {
			return nil, fmt.Errorf("decoding %s list envelope: response object contains neither \"value\" nor \"values\"", e.plural)
		}

		if itemBytes := bytes.TrimSpace(rawItems); len(itemBytes) > 0 && !bytes.Equal(itemBytes, []byte("null")) {
			var items []ExtensionEnvelope[P]
			if err := json.Unmarshal(itemBytes, &items); err != nil {
				return nil, fmt.Errorf("decoding %s list items: %w", e.plural, err)
			}
			all = append(all, items...)
		}

		var next string
		if rawNext, ok := rawObj["nextLink"]; ok {
			if nextBytes := bytes.TrimSpace(rawNext); len(nextBytes) > 0 && !bytes.Equal(nextBytes, []byte("null")) {
				if err := json.Unmarshal(nextBytes, &next); err != nil {
					return nil, fmt.Errorf("decoding %s list nextLink: %w", e.plural, err)
				}
			}
		}

		next = strings.TrimSpace(next)
		if next == "" {
			return all, nil
		}

		resolvedNext, err := e.c.resolveNextURL(currentURL, next)
		if err != nil {
			return nil, err
		}
		currentURL = resolvedNext
	}

	return nil, fmt.Errorf("%s list exceeded maximum page limit (%d)", e.plural, maxExtensionListPages)
}

func (e extensionClient[P]) Get(ctx context.Context, name string) (*ExtensionEnvelope[P], error) {
	path, err := e.itemPath(name)
	if err != nil {
		return nil, err
	}

	raw, err := e.c.doRaw(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("GET %s returned an empty response body", path)
	}

	var env ExtensionEnvelope[P]
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, fmt.Errorf("decoding GET %s response for %q: %w", e.noun, name, err)
	}
	if strings.TrimSpace(env.Name) == "" {
		env.Name = name
	}
	return &env, nil
}

// Create performs a pre-flight GET (returning ErrAlreadyExists if the object exists)
// and then writes a fresh PUT payload.
func (e extensionClient[P]) Create(ctx context.Context, name string, props P) (*ExtensionEnvelope[P], error) {
	if _, err := e.Get(ctx, name); err == nil {
		return nil, fmt.Errorf("%w: %s %q", ErrAlreadyExists, e.noun, name)
	} else if !IsNotFound(err) {
		return nil, err
	}

	return e.put(ctx, name, props, false)
}

// Update reads the current raw properties before PUT and preserves any unmodeled server keys
// (excluding ownership and read-only server metadata keys).
func (e extensionClient[P]) Update(ctx context.Context, name string, props P) (*ExtensionEnvelope[P], error) {
	return e.put(ctx, name, props, true)
}

func (e extensionClient[P]) Put(ctx context.Context, name string, props P) (*ExtensionEnvelope[P], error) {
	return e.put(ctx, name, props, false)
}

func (e extensionClient[P]) put(ctx context.Context, name string, props P, preserveUnmodeled bool) (*ExtensionEnvelope[P], error) {
	path, err := e.itemPath(name)
	if err != nil {
		return nil, err
	}

	normalized := props
	if e.normalize != nil {
		normalized = e.normalize(props)
	}

	typedPayload := ExtensionEnvelope[P]{
		Name:       name,
		Type:       e.wireType,
		Properties: normalized,
	}

	var reqPayload any = typedPayload
	if preserveUnmodeled {
		rawExisting, getErr := e.c.doRaw(ctx, http.MethodGet, path, nil)
		if getErr != nil && (e.requireExisting || !IsNotFound(getErr)) {
			return nil, getErr
		}
		if e.requireExisting && len(bytes.TrimSpace(rawExisting)) == 0 {
			return nil, fmt.Errorf("GET %s before PUT returned an empty response body", path)
		}
		if getErr == nil && len(bytes.TrimSpace(rawExisting)) > 0 {
			if e.validateExisting != nil {
				if valErr := e.validateExisting(name, rawExisting, normalized); valErr != nil {
					return nil, valErr
				}
			}
			var modeled map[string]struct{}
			if e.modeledKeys != nil {
				modeled = e.modeledKeys(normalized)
			}
			mergedProps, mergeErr := mergeUnmodeledPropertiesWithKeys(rawExisting, normalized, modeled)
			if mergeErr != nil {
				return nil, fmt.Errorf("merging unmodeled %s properties for %q: %w", e.noun, name, mergeErr)
			}
			if e.mergeExisting != nil {
				if mergeErr := e.mergeExisting(rawExisting, mergedProps); mergeErr != nil {
					return nil, fmt.Errorf("merging existing %s properties for %q: %w", e.noun, name, mergeErr)
				}
			}
			reqPayload = rawExtensionEnvelope{
				Name:       name,
				Type:       e.wireType,
				Properties: mergedProps,
			}
		}
	}

	raw, err := e.c.doRaw(ctx, http.MethodPut, path, reqPayload)
	if err != nil {
		return nil, err
	}

	if e.refetchAfterPut {
		return e.Get(ctx, name)
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return &typedPayload, nil
	}

	var respEnv ExtensionEnvelope[P]
	if err := json.Unmarshal(trimmed, &respEnv); err != nil {
		return nil, fmt.Errorf("decoding PUT %s response: %w", e.noun, err)
	}
	if strings.TrimSpace(respEnv.Name) == "" {
		respEnv.Name = name
	}
	return &respEnv, nil
}

func mergeUnmodeledProperties[P any](rawExisting []byte, props P) (map[string]json.RawMessage, error) {
	return mergeUnmodeledPropertiesWithKeys(rawExisting, props, nil)
}

func mergeUnmodeledPropertiesWithKeys[P any](rawExisting []byte, props P, modeledOverride map[string]struct{}) (map[string]json.RawMessage, error) {
	encodedProps, err := json.Marshal(props)
	if err != nil {
		return nil, fmt.Errorf("encoding modeled properties: %w", err)
	}

	outProps := make(map[string]json.RawMessage)
	if err := json.Unmarshal(encodedProps, &outProps); err != nil {
		return nil, fmt.Errorf("decoding modeled properties map: %w", err)
	}

	var existing struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(rawExisting), &existing); err != nil {
		return nil, fmt.Errorf("decoding existing envelope properties: %w", err)
	}

	modeled := modeledOverride
	if modeled == nil {
		modeled = modeledJSONKeysForType(reflect.TypeOf(props))
	}
	for k, v := range existing.Properties {
		lower := strings.ToLower(k)
		if _, isModeled := modeled[lower]; isModeled {
			continue
		}
		if _, isExcluded := unmodeledExcludedKeys[lower]; isExcluded {
			continue
		}
		outProps[k] = v
	}

	return outProps, nil
}

func modeledJSONKeysForType(t reflect.Type) map[string]struct{} {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if cached, ok := modeledKeysCache.Load(t); ok {
		return cached.(map[string]struct{})
	}

	keys := make(map[string]struct{})
	collectModeledJSONKeys(t, keys)
	actual, _ := modeledKeysCache.LoadOrStore(t, keys)
	return actual.(map[string]struct{})
}

func collectModeledJSONKeys(t reflect.Type, keys map[string]struct{}) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return
	}

	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		tagName, _, _ := strings.Cut(tag, ",")
		if f.Anonymous && tagName == "" {
			collectModeledJSONKeys(f.Type, keys)
			continue
		}
		name := tagName
		if name == "" {
			name = f.Name
		}
		keys[strings.ToLower(name)] = struct{}{}
	}
}

func (e extensionClient[P]) Delete(ctx context.Context, name string) error {
	path, err := e.itemPath(name)
	if err != nil {
		return err
	}

	if err := e.c.DoJSON(ctx, http.MethodDelete, path, nil, nil); err != nil {
		if IsNotFound(err) {
			return nil
		}
		return err
	}
	return nil
}
