// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package config resolves provider attributes, environment variables, and defaults.
package config

import "time"

const (
	// ProviderName is the Terraform provider type name.
	ProviderName = "sreagent"

	// RegistryAddress is the canonical Terraform Registry source address.
	RegistryAddress = "registry.terraform.io/microsoft/sreagent"

	// DefaultTimeout is the default HTTP request timeout.
	DefaultTimeout = 30 * time.Second
)
