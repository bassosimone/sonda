// SPDX-License-Identifier: GPL-3.0-or-later

package actions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/measured/ptnoprpc"
	"github.com/bassosimone/sonda/internal/scand/ptnopspool"
)

// lookupHost is the internal entry point for resolving domain names.
//
// We use the next resolver only when the previous one returns no address.
func (r *WorkflowRunner) lookupHost(
	ctx context.Context,
	conn WorkflowPtnopConn,
	domain string,
	logger *slog.Logger,
	optimize string,
) ([]string, error) {
	errv := []error{errors.New("cannot resolve the name")}
	for _, resolver := range r.resolvers {
		addrs, err := r.lookupHostWith(ctx, conn, domain, logger, optimize, resolver)
		if err == nil {
			return addrs, nil
		}
		errv = append(errv, fmt.Errorf("%s: %w", resolver, err))
		if ctx.Err() != nil {
			break
		}
	}
	return nil, errors.Join(errv...)
}

// lookupHostWith is like [*WorkflowRunner.lookupHost] but uses the given resolver.
func (r *WorkflowRunner) lookupHostWith(
	ctx context.Context,
	conn WorkflowPtnopConn,
	domain string,
	logger *slog.Logger,
	optimize string,
	resolver netip.AddrPort,
) ([]string, error) {
	a, errA := r.lookupA(ctx, conn, domain, logger, optimize, resolver)
	aaaa, errAAAA := r.lookupAAAA(ctx, conn, domain, logger, optimize, resolver)
	if errA != nil && errAAAA != nil {
		return nil, errors.Join(errA, errAAAA)
	}
	out := append(a, aaaa...)
	runtimex.Assert(len(out) > 0)
	return out, nil
}

func (r *WorkflowRunner) newLookupRequest(
	domain string, optimize string, queryType string, resolver netip.AddrPort) *ptnoprpc.Request {
	return &ptnoprpc.Request{
		AddrPort:     resolver.String(),
		DNSQueryName: domain,
		DNSQueryType: queryType,
		Optimize:     optimize,
		Pipeline:     "dns-over-udp",
		Tags:         r.tags(),
		Timeout:      int64(5 * time.Second),
	}
}

func (r *WorkflowRunner) lookupA(ctx context.Context, conn WorkflowPtnopConn,
	domain string, logger *slog.Logger, optimize string, resolver netip.AddrPort) ([]string, error) {
	result, err := r.runPtnop(ctx, conn, logger, r.newLookupRequest(domain, optimize, "A", resolver))
	if err != nil {
		return nil, err
	}
	return ptnopspool.ResolvedAddrsA(result.SpanDir)
}

func (r *WorkflowRunner) lookupAAAA(ctx context.Context, conn WorkflowPtnopConn,
	domain string, logger *slog.Logger, optimize string, resolver netip.AddrPort) ([]string, error) {
	v6sup := r.supportsV6()
	if v6sup != nil && !*v6sup {
		return nil, errors.New("no answer") // same suffix as the stdlib error for EAI_NODATA
	}
	result, err := r.runPtnop(ctx, conn, logger, r.newLookupRequest(domain, optimize, "AAAA", resolver))
	if err != nil {
		return nil, err
	}
	return ptnopspool.ResolvedAddrsAAAA(result.SpanDir)
}
