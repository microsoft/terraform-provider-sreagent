// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"io"
	"strings"
	"testing"
)

const accStreamPrefix = `{"Action":"start","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/skill"}
{"Action":"run","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/skill","Test":"TestAcc_SkillResource_Lifecycle"}
{"Action":"output","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/skill","Test":"TestAcc_SkillResource_Lifecycle","Output":"=== RUN   TestAcc_SkillResource_Lifecycle\n"}
{"Action":"run","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/skill","Test":"TestAcc_SkillResource_Lifecycle/step"}
{"Action":"pass","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/skill","Test":"TestAcc_SkillResource_Lifecycle/step","Elapsed":1}
{"Action":"pass","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/skill","Test":"TestAcc_SkillResource_Lifecycle","Elapsed":30.2}
{"Action":"pass","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/skill","Elapsed":31}
{"Action":"run","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/github_auth","Test":"TestAcc_GitHubAuthResource_PatLifecycle"}
{"Action":"output","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/github_auth","Test":"TestAcc_GitHubAuthResource_PatLifecycle","Output":"    resource_acc_test.go:97: set SREAGENT_ACC_GITHUB_PAT to run\n"}
{"Action":"output","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/github_auth","Test":"TestAcc_GitHubAuthResource_PatLifecycle","Output":"--- SKIP: TestAcc_GitHubAuthResource_PatLifecycle (0.00s)\n"}
{"Action":"skip","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/github_auth","Test":"TestAcc_GitHubAuthResource_PatLifecycle"}
{"Action":"pass","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/github_auth","Elapsed":0.5}
{"Action":"output","Package":"github.com/microsoft/terraform-provider-sreagent/internal/tfconv","Output":"ok  \tgithub.com/microsoft/terraform-provider-sreagent/internal/tfconv\t0.1s [no tests to run]\n"}
{"Action":"pass","Package":"github.com/microsoft/terraform-provider-sreagent/internal/tfconv","Elapsed":0.1}
`

func summarize(t *testing.T, stream string) *accReport {
	t.Helper()
	r, err := summarizeTestJSON(strings.NewReader(stream), io.Discard, "TestAcc")
	if err != nil {
		t.Fatalf("summarizeTestJSON: %v", err)
	}
	return r
}

func TestAccSummaryCountsTopLevelTests(t *testing.T) {
	t.Parallel()

	r := summarize(t, accStreamPrefix)
	if err := r.err(); err != nil {
		t.Fatalf("err() = %v, want nil", err)
	}
	md := r.markdown()
	for _, want := range []string{
		"| `internal/services/skill` | pass | 1 | 0 | 0 | 31s |",
		"| `internal/services/github_auth` | pass | 0 | 0 | 1 | 500ms |",
		"| **Total** | | 1 | 0 | 1 | |",
		"1 `TestAcc*` test(s) ran, 0 failed, 1 skipped.",
		"- `internal/services/github_auth` TestAcc_GitHubAuthResource_PatLifecycle: set SREAGENT_ACC_GITHUB_PAT to run",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("summary missing %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "tfconv") {
		t.Errorf("summary lists a package with no tests:\n%s", md)
	}
}

func TestAccSummaryFailsWhenNoAcceptanceTestRan(t *testing.T) {
	t.Parallel()

	stream := `{"Action":"run","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/hook","Test":"TestAcc_HookResource_Lifecycle"}
{"Action":"output","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/hook","Test":"TestAcc_HookResource_Lifecycle","Output":"    resource_acc_test.go:12: Acceptance tests skipped unless env 'TF_ACC' set\n"}
{"Action":"skip","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/hook","Test":"TestAcc_HookResource_Lifecycle"}
{"Action":"run","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/hook","Test":"TestUnit_Hook"}
{"Action":"pass","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/hook","Test":"TestUnit_Hook"}
{"Action":"pass","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/hook","Elapsed":2}
`
	err := summarize(t, stream).err()
	if err == nil || !strings.Contains(err.Error(), "no TestAcc* test ran") {
		t.Fatalf("err() = %v, want a no-tests-ran error", err)
	}
}

func TestAccSummaryFailsOnFailedTestOrPackage(t *testing.T) {
	t.Parallel()

	stream := accStreamPrefix + `{"Action":"run","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/hook","Test":"TestAcc_HookResource_Lifecycle"}
{"Action":"fail","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/hook","Test":"TestAcc_HookResource_Lifecycle","Elapsed":4}
{"Action":"fail","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/hook","Elapsed":5}
{"Action":"start","Package":"github.com/microsoft/terraform-provider-sreagent/internal/services/skill_broken"}
`
	r := summarize(t, stream)
	err := r.err()
	if err == nil || !strings.Contains(err.Error(), "1 test(s) failed") || !strings.Contains(err.Error(), "internal/services/hook, internal/services/skill_broken") {
		t.Fatalf("err() = %v, want failed test and packages", err)
	}
	md := r.markdown()
	for _, want := range []string{
		"| `internal/services/hook` | fail | 0 | 1 | 0 | 5s |",
		"| `internal/services/skill_broken` | incomplete | 0 | 0 | 0 | 0s |",
		"- `internal/services/hook` TestAcc_HookResource_Lifecycle",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("summary missing %q:\n%s", want, md)
		}
	}
}
