// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package auth

const (
	// DefaultDataPlaneScope is the default Microsoft Entra OAuth2 scope for the SRE Agent data plane.
	DefaultDataPlaneScope = "https://azuresre.dev/.default"

	// DefaultARMEndpoint is the Azure Public Cloud Resource Manager endpoint.
	DefaultARMEndpoint = "https://management.azure.com"

	// DefaultARMScope is the Azure Public Cloud Resource Manager OAuth2 scope.
	DefaultARMScope = "https://management.azure.com/.default"
)

// Config holds authentication settings resolved from provider configuration
// and environment variables.
type Config struct {
	TenantID                       string
	ClientID                       string
	ClientSecret                   string
	ClientCertificate              string
	ClientCertificatePassword      string
	UseOIDC                        bool
	OIDCToken                      string
	OIDCTokenFilePath              string
	OIDCRequestURL                 string
	OIDCRequestToken               string
	AzureDevOpsServiceConnectionID string
	UseMSI                         bool
	UseDevCLI                      bool
	UseCLI                         bool
	UseCLISet                      bool
	TokenScope                     string
}
