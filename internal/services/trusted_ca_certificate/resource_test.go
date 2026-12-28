// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package trusted_ca_certificate_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/trusted_ca_certificate"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

const testAddress = "sreagent_trusted_ca_certificate.test"

func newCAPEM(t *testing.T, commonName string) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: commonName},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func trustedCAConfig(hostPattern string, certificates ...string) string {
	quoted := make([]string, len(certificates))
	for i, cert := range certificates {
		quoted[i] = fmt.Sprintf("%q", cert)
	}
	return fmt.Sprintf(`
resource "sreagent_trusted_ca_certificate" "test" {
  host_pattern = %q
  certificates = [%s]
}
`, hostPattern, strings.Join(quoted, ", "))
}

type mockTrustedCAServer struct {
	mu          sync.Mutex
	entries     map[string]client.TrustedCAEntry
	deleteCount int
	server      *httptest.Server
}

func newMockTrustedCAServer(t *testing.T) *mockTrustedCAServer {
	t.Helper()
	m := &mockTrustedCAServer{entries: make(map[string]client.TrustedCAEntry)}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockTrustedCAServer) handle(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.URL.Path != "/api/v2/extendedAgent/workspace/trustedCaCertificates" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch r.Method {
	case http.MethodGet:
		entries := make([]client.TrustedCAEntry, 0, len(m.entries))
		for _, entry := range m.entries {
			entries = append(entries, entry)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"value": entries})
	case http.MethodPut:
		var body struct {
			HostPattern  string   `json:"hostPattern"`
			Certificates []string `json:"certificates"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		m.entries[body.HostPattern] = newEntry(body.HostPattern, body.Certificates...)
		_ = json.NewEncoder(w).Encode(m.entries[body.HostPattern])
	case http.MethodDelete:
		m.deleteCount++
		pattern := r.URL.Query().Get("hostPattern")
		if _, ok := m.entries[pattern]; !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"ResourceNotFound"}}`))
			return
		}
		delete(m.entries, pattern)
		w.WriteHeader(http.StatusNoContent)
	}
}

// newEntry mirrors the server: one item per certificate, duplicates removed, and no final newline.
func newEntry(hostPattern string, texts ...string) client.TrustedCAEntry {
	entry := client.TrustedCAEntry{HostPattern: hostPattern}
	seen := map[string]bool{}
	for _, text := range texts {
		for block, rest := pem.Decode([]byte(text)); block != nil; block, rest = pem.Decode(rest) {
			sum := sha256.Sum256(block.Bytes)
			thumbprint := hex.EncodeToString(sum[:])
			if seen[thumbprint] {
				continue
			}
			seen[thumbprint] = true
			entry.Certificates = append(entry.Certificates, client.TrustedCACertificate{
				Thumbprint: thumbprint,
				Subject:    "CN=Example",
				NotAfter:   "2035-01-01T00:00:00+00:00",
				PEM:        strings.TrimSuffix(string(pem.EncodeToMemory(block)), "\n"),
			})
		}
	}
	return entry
}

func TestUnit_TrustedCACertificateResource_LifecycleContract(t *testing.T) {
	t.Parallel()

	srv := newMockTrustedCAServer(t)
	provider := providertest.ProviderBlock(srv.server.URL)
	caA, caB := newCAPEM(t, "A"), newCAPEM(t, "B")
	const pattern = "*.internal.example.com"

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: providertest.ProviderFactories(trusted_ca_certificate.NewResource, trusted_ca_certificate.NewDataSource),
		ResourceAddress:          testAddress,
		CreateConfig:             provider + trustedCAConfig(pattern, caA),
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(testAddress, "host_pattern", pattern),
			resource.TestCheckResourceAttr(testAddress, "certificates.#", "1"),
			resource.TestCheckResourceAttr(testAddress, "certificate_details.#", "1"),
		},
		UpdateConfig: provider + trustedCAConfig(pattern, caA, caB) + `
data "sreagent_trusted_ca_certificate" "read" {
  host_pattern = sreagent_trusted_ca_certificate.test.host_pattern
  depends_on   = [sreagent_trusted_ca_certificate.test]
}
`,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(testAddress, "certificate_details.#", "2"),
			resource.TestCheckResourceAttr("data.sreagent_trusted_ca_certificate.read", "certificates.#", "2"),
			resource.TestCheckTypeSetElemAttr("data.sreagent_trusted_ca_certificate.read", "certificates.*", caB),
		},
		ImportStateID:                        pattern,
		ImportStateVerifyIdentifierAttribute: "host_pattern",
		MutateOutOfBand: func() {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			srv.entries[pattern] = newEntry(pattern, caB)
		},
		DeleteOutOfBand: func() {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			delete(srv.entries, pattern)
		},
		ReplaceConfig: provider + trustedCAConfig("api.example.com", caB),
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(testAddress, "host_pattern", "api.example.com"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			if len(srv.entries) != 0 {
				return fmt.Errorf("expected no remaining entries, found %d", len(srv.entries))
			}
			return nil
		},
	})
}

func TestUnit_TrustedCACertificateResource_EquivalentTextHasNoDiff(t *testing.T) {
	t.Parallel()

	srv := newMockTrustedCAServer(t)
	provider := providertest.ProviderBlock(srv.server.URL)
	caA, caB := newCAPEM(t, "A"), newCAPEM(t, "B")
	bundle := "# Contoso root\r\n" + strings.ReplaceAll(caA, "\n", "\r\n") + caB
	bundleCfg := provider + trustedCAConfig("*", bundle, caA)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(trusted_ca_certificate.NewResource, trusted_ca_certificate.NewDataSource),
		Steps: []resource.TestStep{
			{
				Config: bundleCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testAddress, "certificates.#", "2"),
					resource.TestCheckTypeSetElemAttr(testAddress, "certificates.*", bundle),
					resource.TestCheckResourceAttr(testAddress, "certificate_details.#", "2"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

func TestUnit_TrustedCACertificateResource_ExternalOwnershipGuard(t *testing.T) {
	t.Parallel()

	srv := newMockTrustedCAServer(t)
	provider := providertest.ProviderBlock(srv.server.URL)
	caA, caB := newCAPEM(t, "A"), newCAPEM(t, "B")
	srv.entries["taken.example.com"] = newEntry("taken.example.com", caA)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(trusted_ca_certificate.NewResource, trusted_ca_certificate.NewDataSource),
		Steps: []resource.TestStep{
			{
				Config:      provider + trustedCAConfig("taken.example.com", caB),
				ExpectError: regexp.MustCompile(`Already Exist`),
			},
			{
				Config: provider + trustedCAConfig("api.example.com", caA),
			},
			{
				PreConfig: func() {
					srv.mu.Lock()
					defer srv.mu.Unlock()
					entry := srv.entries["api.example.com"]
					entry.SourcePluginInstallation = "contoso/sre-plugin@1.0.0"
					srv.entries["api.example.com"] = entry
				},
				Config:      provider + trustedCAConfig("api.example.com", caB),
				ExpectError: regexp.MustCompile(`Externally Managed Trusted CA certificate entry[\s\S]*api\.example\.com`),
			},
			{
				Config:  provider + trustedCAConfig("api.example.com", caA),
				Destroy: true,
			},
		},
	})

	if srv.deleteCount != 0 {
		t.Fatalf("expected no DELETE calls for an externally owned entry, got %d", srv.deleteCount)
	}
}

func TestUnit_TrustedCACertificateResource_Validation(t *testing.T) {
	t.Parallel()

	provider := providertest.ProviderBlock("http://127.0.0.1:1")
	ca := newCAPEM(t, "A")
	privateKey := "-----BEGIN PRIVATE " + "KEY-----\nc2VjcmV0\n-----END PRIVATE " + "KEY-----\n"
	malformedKey := strings.Replace(privateKey, "c2VjcmV0", "bad-key!", 1)
	brokenCert := "-----BEGIN CERTIFICATE-----\nbad-cert!\n-----END CERTIFICATE-----\n"
	for _, bundle := range []string{
		malformedKey + ca, ca + malformedKey, brokenCert + ca, ca + brokenCert,
		"unconsumed\n" + ca, ca + "unconsumed", "-----BEGIN CERTIFICATE-----\n" + ca,
		strings.TrimSpace(ca) + ca, ca + "-----BEGIN CERTIFICATE-----\nAQID\n-----END CERTIFICATE-----\n",
	} {
		providertest.ExpectConfigError(t, providertest.ProviderFactories(trusted_ca_certificate.NewResource, trusted_ca_certificate.NewDataSource),
			provider+trustedCAConfig("*", bundle), regexp.MustCompile(`(?s)Invalid CA Certificate.*only CERTIFICATE blocks are allowed`))
	}

	var steps []resource.TestStep
	for _, pattern := range []string{"", "API.example.com", "api.example.com.", "10.0.0.1", "api.example.com:443", "https://api.example.com", "foo.*.com", "*.*.com", "-a.example.com", strings.Repeat("a", 64) + ".com"} {
		steps = append(steps, resource.TestStep{
			Config:      provider + trustedCAConfig(pattern, ca),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`Invalid Host Pattern`),
		})
	}
	steps = append(steps,
		resource.TestStep{
			Config:      provider + trustedCAConfig("*"),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`at least 1`),
		},
		resource.TestStep{
			Config:      provider + trustedCAConfig("*", "certs/root.pem"),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)Invalid CA Certificate.*file\(\)`),
		},
		resource.TestStep{
			Config:      provider + trustedCAConfig("*", ca+privateKey),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`only\s+CERTIFICATE\s+blocks\s+are\s+allowed`),
		},
	)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(trusted_ca_certificate.NewResource, trusted_ca_certificate.NewDataSource),
		Steps:                    steps,
	})
}
