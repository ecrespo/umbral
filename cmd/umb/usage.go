package main

import (
	"context"
	"flag"
	"fmt"
)

type usageTotals struct {
	Calls        int64 `json:"calls"`
	OKCalls      int64 `json:"ok_calls"`
	ErrorCalls   int64 `json:"error_calls"`
	InTokens     int64 `json:"in_tokens"`
	OutTokens    int64 `json:"out_tokens"`
	CostMicroUSD int64 `json:"cost_micro_usd"`
}

type providerUsageRow struct {
	Provider string `json:"provider"`
	usageTotals
}

type modelUsageRow struct {
	Provider string `json:"provider"`
	ModelID  string `json:"model_id"`
	usageTotals
}

type usageSummaryResult struct {
	Period     string             `json:"period"`
	SinceMS    int64              `json:"since_ms"`
	Total      usageTotals        `json:"total"`
	ByProvider []providerUsageRow `json:"by_provider"`
	ByModel    []modelUsageRow    `json:"by_model"`
}

// cmdUsage is `umb usage [--period today|7d|30d|all] [--json]` (REQ-OBS-006).
func cmdUsage(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb usage", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	period := fs.String("period", "30d", "time window: today, 7d, 30d, or all")
	if err := fs.Parse(args); err != nil {
		return exitFailure
	}
	if fs.NArg() > 0 {
		stderr.printf("umb usage: unexpected argument %q\n", fs.Arg(0))
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var result usageSummaryResult
	if err := c.Call(callCtx, "usage.summary", map[string]any{"period": *period}, &result); err != nil {
		return callFailed(stderr, "umb usage: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, result)
	}

	stdout.printf("usage (%s): %d calls (%d ok, %d err) · in %d · out %d · total %d tok · %s\n",
		printable(result.Period),
		result.Total.Calls, result.Total.OKCalls, result.Total.ErrorCalls,
		result.Total.InTokens, result.Total.OutTokens,
		result.Total.InTokens+result.Total.OutTokens,
		formatMicroUSD(result.Total.CostMicroUSD),
	)
	if len(result.ByProvider) == 0 {
		stdout.println("no model calls recorded in this window")
		return exitOK
	}
	stdout.println("\nBy provider:")
	for _, p := range result.ByProvider {
		stdout.printf("  %-16s  calls=%-4d  in=%-8d  out=%-8d  cost=%s\n",
			printable(p.Provider), p.Calls, p.InTokens, p.OutTokens, formatMicroUSD(p.CostMicroUSD))
	}
	stdout.println("\nBy model:")
	for _, m := range result.ByModel {
		stdout.printf("  %-36s  calls=%-4d  in=%-8d  out=%-8d  cost=%s\n",
			printable(m.ModelID), m.Calls, m.InTokens, m.OutTokens, formatMicroUSD(m.CostMicroUSD))
	}
	return exitOK
}

func formatMicroUSD(micro int64) string {
	return fmt.Sprintf("$%.4f", float64(micro)/1_000_000.0)
}
