// Command curl_proxy is a curl-compatible HTTP client that routes every request
// through an AWS API Gateway in a single region, so the target sees the
// gateway's IP addresses instead of the client's.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/r9Mody/curl_proxy/internal/awsx"
	"github.com/r9Mody/curl_proxy/internal/cli"
	"github.com/r9Mody/curl_proxy/internal/config"
	"github.com/r9Mody/curl_proxy/internal/gateway"
	"github.com/r9Mody/curl_proxy/internal/state"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	opts, err := cli.Parse(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "curl_proxy: %s\n", err)
		return 2
	}

	if opts.Help {
		fmt.Fprint(os.Stdout, cli.Usage())
		return 0
	}
	if opts.Version {
		fmt.Fprintf(os.Stdout, "curl_proxy %s\n", cli.Version)
		return 0
	}

	// A missing URL must not trigger config bootstrap.
	if opts.URL == "" {
		fmt.Fprintln(os.Stderr, "curl_proxy: no URL specified")
		return 2
	}

	// Whether transfer errors are shown. Silent hides them unless -S is set.
	errorsVisible := !opts.Silent || opts.ShowError
	reportError := func(e error) {
		if errorsVisible {
			fmt.Fprintf(os.Stderr, "curl_proxy: %s\n", e)
		}
	}

	// Load (and if needed bootstrap) the config. This is where the template is
	// created on first run.
	cfg, path, err := config.Load()
	if errors.Is(err, config.ErrCreatedTemplate) {
		fmt.Fprintf(os.Stderr, "curl_proxy: created a config template at %s\n", path)
		fmt.Fprintln(os.Stderr, "Fill in your AWS access_key_id, secret_access_key and region, then run again.")
		return 1
	}
	if err != nil {
		reportError(err)
		return 1
	}

	if !cfg.Valid() {
		reportError(fmt.Errorf("AWS credentials in %s are empty; fill them in and run again", path))
		return 1
	}

	awsCfg := awsx.Config(cfg)

	// Validate the credentials before touching the gateway or the target.
	vctx, vcancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer vcancel()
	if err := awsx.Validate(vctx, awsCfg); err != nil {
		reportError(fmt.Errorf("AWS credentials are invalid: %v", err))
		return 1
	}

	st, err := state.Load()
	if err != nil {
		reportError(err)
		return 1
	}

	mgr := gateway.NewManager(awsCfg, cfg.AWS.Region, st)
	runner := &cli.Runner{Manager: mgr, Stdout: os.Stdout, Stderr: os.Stderr}

	ctx := context.Background()
	var cancel context.CancelFunc
	if opts.MaxTimeSet {
		ctx, cancel = context.WithTimeout(ctx, time.Duration(opts.MaxTime*float64(time.Second)))
		defer cancel()
	}

	if _, err := runner.Run(ctx, opts); err != nil {
		reportError(err)
		return 1
	}
	return 0
}
