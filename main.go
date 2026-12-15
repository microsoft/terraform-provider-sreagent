// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider"
	providerconfig "github.com/microsoft/terraform-provider-sreagent/internal/provider/config"
)

var version = "dev"

func main() {
	var debug bool
	var showVersion bool

	flag.BoolVar(&debug, "debug", false, "run the provider with support for debuggers like delve")
	flag.BoolVar(&showVersion, "version", false, "print provider version and exit")
	flag.Parse()

	if showVersion {
		fmt.Println(version)
		os.Exit(0)
	}

	opts := providerserver.ServeOpts{
		Address: providerconfig.RegistryAddress,
		Debug:   debug,
	}

	if err := providerserver.Serve(context.Background(), provider.New(version), opts); err != nil {
		log.Fatal(err.Error())
	}
}
