// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/cmd/internal/plugincommand"
	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
	"github.com/bassosimone/sonda/internal/measured/ptnoprpc"
	"github.com/bassosimone/vflag"
)

func main() {
	plugincommand.Main(0, realMain)
}

const shortDescr = "Run a measurement pipeline using the ptnop engine."

func realMain(ctx context.Context, args []string) error {
	// 1. Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// 2. Parse command line flags.
	opts := &ptnoprpc.Request{}
	var (
		bodyFile    = ""
		dryRun      = false
		ptnopSocket = filepath.Join(config.MeasuredRuntimeDir, ptnoprpc.SocketName)
		timeout     = 30 * time.Second
	)
	fset := vflag.NewFlagSet("sonda-measure-ptnop", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stdout = env.UsageStdout
	fset.Stderr = env.Stderr

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription(shortDescr,
		"The measurement runs in the remote `sonda-measured` process, with "+
			"which we communicate using a Unix domain socket.",
		"Output",
		"    NDJSON. We copy the remote structured logs while the measurement runs.",
		"    The last line is a `sondaRemoteMeasurementResult` event containing:",
		"        error",
		"            remote measurement error (empty on success)",
		"        exitCode",
		"            remote measurement exit code",
		"Pipeline",
		"    dns-over-https",
		"        Requires: `--addr-port <addrport>`",
		"        Requires: `--sni <host>`",
		"        Requires: `--http-method POST`",
		"        Requires: `--http-scheme https`",
		"        Requires: `--http-host <host>`",
		"        Requires: `--url-path <path>`",
		"        Requires: `--dns-query-name <name>`",
		"        Requires: `--dns-query-type <type>`",
		"        Suggests: `--alpn h2 --alpn http/1.1`",
		"        Suggests: `--url-query <query>`",
		"    dns-over-tcp",
		"        Requires: `--addr-port <addrport>`",
		"        Requires: `--dns-query-name <name>`",
		"        Requires: `--dns-query-type <type>`",
		"    dns-over-tls",
		"        Requires: `--addr-port <addrport>`",
		"        Requires: `--sni <host>`",
		"        Requires: `--dns-query-name <name>`",
		"        Requires: `--dns-query-type <type>`",
		"        Suggests: `--alpn dot`",
		"    dns-over-udp",
		"        Requires: `--addr-port <addrport>`",
		"        Requires: `--dns-query-name <name>`",
		"        Requires: `--dns-query-type <type>`",
		"    http",
		"        Requires: `--addr-port <addrport>`",
		"        Requires: `--http-method <method>`",
		"        Requires: `--http-scheme http`",
		"        Requires: `--http-host <host>`",
		"        Requires: `--url-path <path>`",
		"        Suggests: `--http-header <key:value> ...`",
		"        Suggests: `--http-body-file <file>`",
		"        Suggests: `--http-max-response-body-size <size>`",
		"        Suggests: `--http-response-body-timeout-is-ok`",
		"        Suggests: `--url-query <query>`",
		"    https",
		"        Requires: `--addr-port <addrport>`",
		"        Requires: `--sni <host>`",
		"        Requires: `--http-method <method>`",
		"        Requires: `--http-scheme https`",
		"        Requires: `--http-host <host>`",
		"        Requires: `--url-path <path>`",
		"        Suggests: `--alpn h2 --alpn http/1.1`",
		"        Suggests: `--http-header <key:value> ...`",
		"        Suggests: `--http-body-file <file>`",
		"        Suggests: `--http-max-response-body-size <size>`",
		"        Suggests: `--http-response-body-timeout-is-ok`",
		"        Suggests: `--url-query <query>`",
		"    tcp",
		"        Requires: `--addr-port <addrport>`",
		"    tls",
		"        Requires: `--addr-port <addrport>`",
		"        Requires: `--sni <host>`",
		"        Suggests: `--alpn <alpn> ...`",
		"    stun",
		"        Requires: `--addr-port <addrport>`",
		"Exit Code",
		"    0 (success)",
		"    1 (measurement error)",
		"    2 (usage error)",
		"    3 (unix socket dial error)",
		"    4 (any other error)")

	upr.AddExamples(
		"dns-over-https",
		"    sonda-measure-ptnop \\\n"+
			"          --pipeline dns-over-https \\\n"+
			"          --addr-port 8.8.8.8:443 \\\n"+
			"          --sni dns.google \\\n"+
			"          --http-method POST \\\n"+
			"          --http-scheme https \\\n"+
			"          --http-host dns.google \\\n"+
			"          --url-path /dns-query \\\n"+
			"          --dns-query-name www.example.com \\\n"+
			"          --dns-query-type A \\\n"+
			"          --alpn h2 --alpn http/1.1",
		"dns-over-tcp",
		"    sonda-measure-ptnop \\\n"+
			"          --pipeline dns-over-tcp \\\n"+
			"          --addr-port 8.8.8.8:53 \\\n"+
			"          --dns-query-name www.example.com \\\n"+
			"          --dns-query-type A",
		"dns-over-tls",
		"    sonda-measure-ptnop \\\n"+
			"          --pipeline dns-over-tls \\\n"+
			"          --addr-port 8.8.8.8:853 \\\n"+
			"          --sni dns.google \\\n"+
			"          --dns-query-name www.example.com \\\n"+
			"          --dns-query-type A \\\n"+
			"          --alpn dot",
		"dns-over-udp",
		"    sonda-measure-ptnop \\\n"+
			"          --pipeline dns-over-udp \\\n"+
			"          --addr-port 8.8.8.8:53 \\\n"+
			"          --dns-query-name www.example.com \\\n"+
			"          --dns-query-type A",
		"http",
		"    sonda-measure-ptnop \\\n"+
			"          --pipeline http \\\n"+
			"          --addr-port 1.1.1.1:80 \\\n"+
			"          --http-method GET \\\n"+
			"          --http-scheme http \\\n"+
			"          --http-host 1.1.1.1 \\\n"+
			"          --url-path /",
		"https",
		"    sonda-measure-ptnop \\\n"+
			"          --pipeline https \\\n"+
			"          --addr-port 1.1.1.1:443 \\\n"+
			"          --sni 1.1.1.1 \\\n"+
			"          --http-method GET \\\n"+
			"          --http-scheme https \\\n"+
			"          --http-host 1.1.1.1 \\\n"+
			"          --url-path / \\\n"+
			"          --alpn h2 --alpn http/1.1",
		"tcp",
		"    sonda-measure-ptnop \\\n"+
			"          --pipeline tcp \\\n"+
			"          --addr-port 1.1.1.1:443",
		"tls",
		"    sonda-measure-ptnop \\\n"+
			"          --pipeline tls \\\n"+
			"          --addr-port 1.1.1.1:443 \\\n"+
			"          --sni 1.1.1.1 \\\n"+
			"          --alpn h2 --alpn http/1.1",
		"stun",
		"    sonda-measure-ptnop \\\n"+
			"          --pipeline stun \\\n"+
			"          --addr-port 74.125.250.129:19302",
	)

	fset.BoolVar(&dryRun, 'n', "dry-run", "Print RPC request to the stdout and exit.")

	fset.StringSliceVar(&opts.ALPN, 0, "alpn",
		"Negotiate the given `PROTO` using the TLS ALPN extension.",
		"Repeat to negotiate multiple protocols.")

	fset.StringVar(&opts.AddrPort, 0, "addr-port",
		"Connect to the transport endpoint at `ADDRPORT`.",
		"Quote IPv6 addresses using `[` and `]`.")

	fset.StringVar(&opts.DNSQueryName, 0, "dns-query-name",
		"Use the given DNS query `NAME`.")

	fset.StringVar(&opts.DNSQueryType, 0, "dns-query-type",
		"Use the given DNS query `TYPE` (e.g., A, AAAA).")

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	fset.StringVar(&bodyFile, 'o', "http-body-file",
		"Write the HTTP response body to `FILE`.",
		"Default: do not request the HTTP response body.")

	fset.StringSliceVar(&opts.HTTPHeaders, 0, "http-header",
		"Send the given HTTP request `HEADER` (`KEY: VALUE`).",
		"Repeat to set additional headers.")

	fset.StringVar(&opts.HTTPHost, 0, "http-host",
		"Use `HOST` as the host header value.")

	fset.Int64Var(&opts.HTTPMaxResponseBodySize, 0, "http-max-response-body-size",
		"Stop reading the HTTP response body after `N` bytes.",
		"This setting only applies to the `http` and `https` pipelines.",
		"A zero (or negative) value disables this functionality.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&opts.HTTPMethod, 0, "http-method",
		"Use `METHOD` as the request method.")

	fset.BoolVar(&opts.HTTPResponseBodyTimeoutIsOK, 0, "http-response-body-timeout-is-ok",
		"Treat a timeout while reading the HTTP response body as a success.",
		"This setting only applies to the `http` and `https` pipelines.",
		"Default: @DEFAULT_VALUE@.")

	fset.StringVar(&opts.HTTPScheme, 0, "http-scheme",
		"Use `SCHEME` as the URL scheme.")

	fset.StringVar(&opts.Optimize, 0, "optimize",
		"Ask `sonda-measured` to optimize the events for `GOAL` (`size`, `speed`).",
		"    - size: optimizes for reducing the structured logs size",
		"    - speed: like size but includes some I/O events to compute speeds",
		"Default: empty, meaning emit all events.")

	fset.StringVar(&opts.Pipeline, 0, "pipeline",
		"Use `PIPELINE` as the measurement pipeline.")

	fset.StringVar(&ptnopSocket, 0, "ptnop-socket",
		"Unix domain socket `PATH` of the `sonda-measured` ptnop service.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&opts.SNI, 0, "sni",
		"Use `HOST` in the TLS SNI extension.")

	fset.StringSliceVar(&opts.Tags, 0, "tag",
		"Annotate the structured logs with the given `KEY=VALUE` tag.",
		"The `KEY` must be one of: "+strings.Join(ptnoprpc.TagKeys, ", ")+".",
		"Repeat to annotate the logs with multiple tags.")

	fset.DurationVar(&timeout, 0, "timeout",
		"Timeout the measurement after `DURATION`.",
		"Default value: `@DEFAULT_VALUE@`.")

	fset.StringVar(&opts.URLPath, 0, "url-path",
		"Use the given `PATH` as the URL path.")

	fset.StringVar(&opts.URLQuery, 0, "url-query",
		"Use the given `RAW_QUERY` as the already-encoded URL query.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using vflag.ExitOnError

	// If the user provided no arguments, print the help.
	if len(args) <= 0 {
		fset.PrintUsageString(fset.Stdout)
		env.Exit(0)
	}

	// Backpatch the request fields we expose differently on the command line.
	opts.HTTPBodyFile = bodyFile != ""
	opts.Timeout = int64(timeout)

	// 3. Honor the `-n/--dry-run` flag.
	if dryRun {
		fmt.Fprintf(env.Stdout, "%s\n", runtimex.PanicOnError1(json.Marshal(opts)))
		env.Exit(0)
	}

	// 4. Create the structured logger.
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))

	// 5. Refuse to run inside `sonda spool-run`.
	if env.Getenv("SONDA_SPAN_ID") != "" {
		logger.Error("cannot run inside `sonda spool-run`")
		env.Exit(2)
	}

	// 6. Open the body file, if needed.
	var filep testable.File
	body := io.Writer(io.Discard)
	if bodyFile != "" {
		var err error
		filep, err = env.OpenFile(bodyFile, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if err != nil {
			logger.Error("env.OpenFile", slog.Any("err", err))
			env.Exit(4)
		}
		defer filep.Close()
		body = filep
	}

	// 7. Create the connection with `sonda-measured`.
	uconn, err := unixrpc.DialUnix(ctx, env, ptnopSocket)
	if err != nil {
		logger.Error("unixrpc.DialUnix", slog.Any("err", err))
		env.Exit(3)
	}
	defer uconn.Close()
	conn := ptnoprpc.NewClientConn(uconn)

	// 8. Send the request and stream the response.
	//
	// The events go to the stdout while the measurement runs.
	rr, err := conn.RoundTrip(ctx, opts)
	if err != nil {
		logger.Error("conn.RoundTrip", slog.Any("err", err))
		env.Exit(4)
	}
	rr.Events = env.Stdout
	rr.Body = body
	result, err := rr.Read(ctx)
	if err != nil {
		logger.Error("rr.Read", slog.Any("err", err))
		env.Exit(4)
	}

	// Close the body file explicitly to check the error.
	if filep != nil {
		if err := filep.Close(); err != nil {
			logger.Error("filep.Close", slog.Any("err", err))
			env.Exit(4)
		}
	}

	// 9. Print the result to the stdout.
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
		slog.String("error", result.Error),
		slog.Int("exitCode", result.ExitCode),
	)

	// 10. Use the same exit code as the remote invocation.
	env.Exit(result.ExitCode)
	return nil
}
