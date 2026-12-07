package main

import (
	"flag"
	"io"

	"github.com/ecrespo/umbral/internal/appinfo"
)

func cmdAbout(args []string, out, errOut *printer) int {
	fs := flag.NewFlagSet("about", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		errOut.printf("umb about: %v\n", err)
		return exitFailure
	}
	if fs.NArg() > 0 {
		errOut.printf("umb about: unexpected arguments\n")
		return exitFailure
	}
	info := appinfo.Current(buildVersion())
	if *asJSON {
		return printJSON(out, errOut, info)
	}
	out.print(info.FormatText())
	return exitOK
}
