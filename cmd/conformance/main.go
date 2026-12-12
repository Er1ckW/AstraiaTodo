package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"astraia-todo/pkg/conformance"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: conformance <vectors|e2e|fault-server> [flags]")
		os.Exit(2)
	}

	switch os.Args[1] {
	case "vectors":
		fs := flag.NewFlagSet("vectors", flag.ExitOnError)
		dir := fs.String("dir", filepath.Join("conformance", "vectors"), "path to golden vectors directory")
		_ = fs.Parse(os.Args[2:])

		results, err := conformance.RunAllVectors(*dir)
		for _, r := range results {
			status := "PASS"
			if !r.Passed {
				status = fmt.Sprintf("FAIL (%v)", r.Err)
			}
			fmt.Printf("[VECTOR] %-34s %s\n", r.Name, status)
		}
		if err != nil {
			os.Exit(1)
		}

	case "e2e":
		results, err := conformance.RunAllE2E()
		for _, r := range results {
			status := "PASS"
			if !r.Passed {
				status = fmt.Sprintf("FAIL (%v)", r.Err)
			}
			fmt.Printf("[E2E]    %-48s %s\n", r.Name, status)
		}
		if err != nil {
			os.Exit(1)
		}

	case "fault-server":
		fs := flag.NewFlagSet("fault-server", flag.ExitOnError)
		addr := fs.String("addr", ":18080", "listen address")
		token := fs.String("token", "conformance-token", "bearer token")
		drift := fs.Duration("clock-offset", 0, "simulated server clock offset")
		_ = fs.Parse(os.Args[2:])

		srv, err := conformance.NewFaultServer(*token, nil)
		if err != nil {
			log.Fatalf("init fault server: %v", err)
		}
		defer srv.Close()
		if *drift != 0 {
			srv.SetClockOffset(*drift)
		}
		log.Printf("astraia conformance fault-server listening on %s (token=%s, clock_offset=%s)", *addr, *token, *drift)
		httpSrv := &http.Server{
			Addr:              *addr,
			Handler:           srv,
			ReadHeaderTimeout: 10 * time.Second,
		}
		log.Fatal(httpSrv.ListenAndServe())

	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q (expected vectors, e2e, or fault-server)\n", os.Args[1])
		os.Exit(2)
	}
}
