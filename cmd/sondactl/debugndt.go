// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
	"github.com/bassosimone/sonda/internal/measured/ndtrpc"
	"github.com/bassosimone/sonda/internal/ndt/ndtguts"
	"github.com/bassosimone/vflag"
)

const debugNdtShortDescr = "Run an ndt7 download and upload test."

func debugNdtMain(ctx context.Context, args []string) error {
	// 1. Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// 2. Parse command line flags.
	opts := &ndtrpc.Request{}
	var (
		dryRun    = false
		ndtSocket = filepath.Join(config.DefaultMeasuredRuntimeDir(env), ndtrpc.SocketName)
	)
	fset := vflag.NewFlagSet("sondactl debug ndt", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stdout = env.UsageStdout
	fset.Stderr = env.Stderr

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription(debugNdtShortDescr,
		"The measurement runs in the remote `sonda-measured` process, with "+
			"which we communicate using a Unix domain socket.",
		"Without `--address`, we use the M-Lab locate service to select the "+
			"server and the `--locate-*` flags restrict the selection.",
		"Output",
		"    NDJSON. We copy the remote structured logs while the measurement runs.",
		"    The last line is a `sondaRemoteMeasurementResult` event containing:",
		"        download",
		"            ndt7 download result as archived by m-lab/ndt-server (or null)",
		"        error",
		"            remote measurement error (empty on success)",
		"        exitCode",
		"            remote measurement exit code",
		"        upload",
		"            ndt7 upload result as archived by m-lab/ndt-server (or null)",
		"Exit Code",
		"    0 (success)",
		"    1 (measurement error)",
		"    2 (usage error)",
		"    3 (unix socket dial error)",
		"    4 (any other error)")

	upr.AddExamples(
		"Using locate to select the server",
		"    sondactl debug ndt",
		"Using a specific server",
		"    sondactl debug ndt --address ndt.example.com")

	fset.StringVar(&opts.Address, 'A', "address",
		"Set the server `ADDR` to use.",
		"The `ADDR` may be an IP address or a domain name.",
		"If unset, we use locate to select a suitable server.")

	fset.StringVar(&opts.CCA, 0, "cca",
		"Use `CCA` as the TCP congestion control algorithm (e.g., `bbr`).",
		"The default is the system default. Only works on Linux.")

	fset.BoolVar(&dryRun, 'n', "dry-run", "Print RPC request to the stdout and exit.")

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	fset.StringVar(&opts.HostHeaderOverride, 0, "host-header-override",
		"Use `HOSTNAME` as the HTTP host header.",
		"The default is to use the value of `--address`.",
		"Only used with `--address`.")

	fset.StringVar(&opts.LocateCountry, 0, "locate-country",
		"Restrict locate query to the given `COUNTRY`.")

	fset.StringVar(&opts.LocateHostname, 0, "locate-hostname",
		"Use `HOSTNAME` as the locate service hostname.",
		"Well-known values:",
		"        - "+ndtguts.LocateHostnameProduction+" (default)",
		"        - "+ndtguts.LocateHostnameStaging,
		"        - "+ndtguts.LocateHostnameSandbox)

	fset.StringVar(&opts.LocateMachineType, 0, "locate-machine-type",
		"Restrict locate query to the given `MACHINE_TYPE`.",
		"Valid values: `physical` and `virtual`.")

	fset.StringVar(&opts.LocateOrg, 0, "locate-org",
		"Restrict locate query to servers managed by the given `ORG`.",
		"Use `mlab` to only select M-Lab-managed servers.")

	fset.StringSliceVar(&opts.LocateSites, 0, "locate-site",
		"Restrict locate query to servers within the given `SITE`.",
		"Can be repeated to select multiple sites.")

	fset.BoolVar(&opts.LocateStrict, 0, "locate-strict",
		"Cause locate to fail the request if there are no servers within the "+
			"country selected by the `--locate-country` flag.")

	fset.StringVar(&ndtSocket, 0, "ndt-socket",
		"Unix domain socket `PATH` of the `sonda-measured` ndt service.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.Uint16Var(&opts.Port, 'p', "port",
		"Set the server `PORT` to use.",
		"Zero means deducing the port from the scheme.",
		"Only used with `--address`.")

	fset.StringVar(&opts.Scheme, 's', "scheme",
		"Use `SCHEME` as the WebSocket URL scheme.",
		"Valid values: `ws` (cleartext) and `wss` (TLS, the default).")

	fset.BoolVar(&opts.SkipVerify, 'k', "skip-verify",
		"Skip TLS certificate verification.",
		"Only used with `--address`.")

	fset.StringVar(&opts.SNIOverride, 0, "sni-override",
		"Use `HOSTNAME` as the TLS handshake SNI.",
		"The default is to use the value of `--address`.",
		"Only used with `--address`.")

	fset.StringVar(&opts.UserAgent, 0, "user-agent",
		"Use `USER_AGENT` as the User-Agent header for locate and ndt7 servers.",
		"The default is chosen by `sonda-measured`.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using vflag.ExitOnError

	// 3. Honor the `-n/--dry-run` flag.
	if dryRun {
		fmt.Fprintf(env.Stdout, "%s\n", runtimex.PanicOnError1(json.Marshal(opts)))
		env.Exit(0)
	}

	// 4. Create the structured logger.
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))

	// 5. Create the connection with `sonda-measured`.
	uconn, err := unixrpc.DialUnix(ctx, env, ndtSocket)
	if err != nil {
		logger.Error("unixrpc.DialUnix", slog.Any("err", err))
		env.Exit(3)
	}
	conn := ndtrpc.NewClientConn(uconn)
	defer conn.Close()

	// 6. Send the request and stream the response.
	//
	// The events go to the stdout while the measurement runs.
	rr, err := conn.RoundTrip(ctx, opts)
	if err != nil {
		logger.Error("conn.RoundTrip", slog.Any("err", err))
		env.Exit(4)
	}
	rr.Events = env.Stdout
	result, err := rr.Read(ctx)
	if err != nil {
		logger.Error("rr.Read", slog.Any("err", err))
		env.Exit(4)
	}

	// 7. Print the result to the stdout.
	//
	// Like `sonda-measured`, we omit the top-level time field, so that this
	// line has the same shape as the structured logs we copied above.
	stdoutLogger := slog.New(slog.NewJSONHandler(env.Stdout, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
			if attr.Key == slog.TimeKey && len(groups) <= 0 {
				return slog.Attr{}
			}
			return attr
		},
	}))
	stdoutLogger.Info(
		"sondaRemoteMeasurementResult",
		slog.Any("download", result.Download),
		slog.String("error", result.Error),
		slog.Int("exitCode", result.ExitCode),
		slog.Any("upload", result.Upload),
	)

	// 8. Use the same exit code as the remote invocation.
	env.Exit(result.ExitCode)
	return nil
}
