// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Command sweep lists, and with -apply deletes, objects named tfacc-* or
// tfprobe-* on one SRE Agent. Run it through
// `go run -C tools ./cmd/providertool sweep -endpoint <url> [-apply]`.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/microsoft/terraform-provider-sreagent/internal/auth"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	providerconfig "github.com/microsoft/terraform-provider-sreagent/internal/provider/config"
	"github.com/microsoft/terraform-provider-sreagent/internal/sweep"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.LookupEnv); err != nil {
		fmt.Fprintf(os.Stderr, "sweep: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer, lookup providerconfig.EnvLookup) error {
	fs := flag.NewFlagSet("sweep", flag.ContinueOnError)
	fs.SetOutput(out)
	endpoint := fs.String("endpoint", "", "Data-plane endpoint of the dedicated test agent (required; never read from SREAGENT_ENDPOINT)")
	apply := fs.Bool("apply", false, "Delete matched objects; without it the sweep only lists them")
	timeout := fs.Duration("timeout", 10*time.Minute, "Overall time limit")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*endpoint) == "" {
		return errors.New("-endpoint is required; the sweeper does not fall back to SREAGENT_ENDPOINT or ARM discovery")
	}

	resolved, diags := providerconfig.Resolve(providerconfig.ProviderModel{}, lookup)
	if diags.HasError() {
		return fmt.Errorf("resolving authentication settings: %v", diags)
	}
	cred, _, err := auth.NewCredential(resolved.Auth)
	if err != nil {
		return err
	}
	c, err := client.New(client.Options{
		Endpoint:        *endpoint,
		TenantID:        resolved.Auth.TenantID,
		TokenScope:      resolved.TokenScope,
		ProviderVersion: "sweep",
		Timeout:         resolved.Timeout,
		Credential:      cred,
	})
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	res, runErr := sweep.Run(ctx, c, sweep.Kinds(), sweep.Options{Apply: *apply, Out: out})
	if *apply {
		_, _ = fmt.Fprintf(out, "matched %d test object(s), deleted %d\n", res.Matched, res.Deleted)
	} else {
		_, _ = fmt.Fprintf(out, "matched %d test object(s); dry run, pass -apply to delete\n", res.Matched)
	}
	return runErr
}
