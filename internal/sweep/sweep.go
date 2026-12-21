// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package sweep deletes leftover acceptance-test and live-probe objects from a
// dedicated SRE Agent. It only touches objects whose names start with one of
// Prefixes and only deletes them when Options.Apply is set.
package sweep

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
)

// Prefixes lists the name prefixes that mark test-owned objects. Acceptance
// tests use tfacc- and manual live probes use tfprobe-.
var Prefixes = []string{"tfacc-", "tfprobe-"}

// Kind is one data-plane collection the sweeper can list and delete.
type Kind struct {
	Name   string
	List   func(ctx context.Context, c *client.Client) ([]string, error)
	Delete func(ctx context.Context, c *client.Client, name string) error
}

// Kinds returns the swept collections in deletion order. Objects that other
// objects reference (common prompts, skills, tools, hooks) come after the
// objects that reference them (subagents, response plans, scheduled tasks,
// and HTTP triggers).
func Kinds() []Kind {
	return []Kind{
		{"subagent", names((*client.Client).ListSubagents), del((*client.Client).DeleteSubagent)},
		{"response_plan", names((*client.Client).ListResponsePlans), del((*client.Client).DeleteResponsePlan)},
		{"scheduled_task", names((*client.Client).ListScheduledTasks), del((*client.Client).DeleteScheduledTask)},
		{"http_trigger", names((*client.Client).ListHTTPTriggers), del((*client.Client).DeleteHTTPTrigger)},
		{"hook", names((*client.Client).ListHooks), del((*client.Client).DeleteHook)},
		{"skill", names((*client.Client).ListSkills), del((*client.Client).DeleteSkill)},
		{"tool", names((*client.Client).ListTools), del((*client.Client).DeleteTool)},
		{"common_prompt", names((*client.Client).ListCommonPrompts), del((*client.Client).DeleteCommonPrompt)},
		{"knowledge_file", names((*client.Client).ListKnowledgeFiles), del((*client.Client).DeleteKnowledgeFile)},
		{"repository", names((*client.Client).ListRepositories), del((*client.Client).DeleteRepository)},
		{"plugin_installation", listPluginInstallations, del((*client.Client).DeletePluginInstallation)},
		{"plugin_marketplace", names((*client.Client).ListPluginMarketplaces), del((*client.Client).DeletePluginMarketplace)},
		{"a2a_outgoing_connection", names((*client.Client).ListA2AOutgoingConnections), del((*client.Client).DeleteA2AOutgoingConnection)},
		{"azure_devops_auth", listAzureDevOpsAuths, del((*client.Client).DeleteAzureDevOpsAuth)},
	}
}

func names[P any](list func(*client.Client, context.Context) ([]client.ExtensionEnvelope[P], error)) func(context.Context, *client.Client) ([]string, error) {
	return func(ctx context.Context, c *client.Client) ([]string, error) {
		items, err := list(c, ctx)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(items))
		for _, item := range items {
			out = append(out, item.Name)
		}
		return out, nil
	}
}

func del(f func(*client.Client, context.Context, string) error) func(context.Context, *client.Client, string) error {
	return func(ctx context.Context, c *client.Client, name string) error {
		return f(c, ctx, name)
	}
}

func listPluginInstallations(ctx context.Context, c *client.Client) ([]string, error) {
	items, err := c.ListPluginInstallations(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.Metadata.Name)
	}
	return out, nil
}

func listAzureDevOpsAuths(ctx context.Context, c *client.Client) ([]string, error) {
	items, err := c.ListAzureDevOpsAuths(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.Name)
	}
	return out, nil
}

// IsTestName reports whether name starts with one of Prefixes, ignoring case.
func IsTestName(name string) bool {
	lower := strings.ToLower(name)
	for _, p := range Prefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

// Options controls a sweep run.
type Options struct {
	// Apply deletes matched objects. When false, Run only reports them.
	Apply bool
	// Out receives one line per matched, deleted, or skipped collection.
	Out io.Writer
}

// Result counts matched and deleted objects.
type Result struct {
	Matched int
	Deleted int
}

// Run lists every kind, reports test-owned objects, and deletes them when
// opts.Apply is set. Run skips a collection whose route is unavailable on the
// target agent and returns the joined list and delete errors.
func Run(ctx context.Context, c *client.Client, kinds []Kind, opts Options) (Result, error) {
	out := opts.Out
	if out == nil {
		out = io.Discard
	}
	var res Result
	var errs []error
	for _, k := range kinds {
		all, err := k.List(ctx, c)
		if err != nil {
			if errors.Is(err, client.ErrRouteUnavailable) || client.IsEmptyNotFound(err) {
				_, _ = fmt.Fprintf(out, "skip %s: list route unavailable on this agent\n", k.Name)
				continue
			}
			errs = append(errs, fmt.Errorf("listing %s: %w", k.Name, err))
			continue
		}
		for _, name := range all {
			if !IsTestName(name) {
				continue
			}
			res.Matched++
			if !opts.Apply {
				_, _ = fmt.Fprintf(out, "would delete %s %s\n", k.Name, name)
				continue
			}
			if err := k.Delete(ctx, c, name); err != nil && !client.IsNotFound(err) {
				errs = append(errs, fmt.Errorf("deleting %s %s: %w", k.Name, name, err))
				continue
			}
			res.Deleted++
			_, _ = fmt.Fprintf(out, "deleted %s %s\n", k.Name, name)
		}
	}
	return res, errors.Join(errs...)
}
