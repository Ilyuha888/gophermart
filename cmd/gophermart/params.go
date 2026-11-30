// AI-log: ported by an agent (Claude) from the owner's metrics-alerting params; the owner chose the fields, os.Getenv and env over flag.

package main

import (
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
)

type params struct {
	runAddress     string
	databaseURI    string
	accrualAddress string
	jwtSecret      string
	logLevel       slog.Level
}

func parseParams(args []string) (params, error) {
	var p params
	fs := flag.NewFlagSet("gophermart", flag.ContinueOnError)

	fs.StringVar(&p.runAddress, "a", "localhost:8080", "address and port to listen on")
	fs.StringVar(&p.databaseURI, "d", "", "PostgreSQL connection string")
	fs.StringVar(&p.accrualAddress, "r", "", "address of the accrual system")
	fs.TextVar(&p.logLevel, "log-level", slog.LevelInfo, "log level")
	if err := fs.Parse(args); err != nil {
		return p, err
	}
	if fs.NArg() > 0 {
		return p, fmt.Errorf("unexpected arguments: %v", fs.Args())
	}

	// An empty variable behaves as unset, so it never replaces a flag with nothing.
	if v := os.Getenv("RUN_ADDRESS"); v != "" {
		p.runAddress = v
	}
	if v := os.Getenv("DATABASE_URI"); v != "" {
		p.databaseURI = v
	}
	if p.databaseURI == "" {
		return p, errors.New("neither -d nor DATABASE_URI is set")
	}
	if v := os.Getenv("ACCRUAL_SYSTEM_ADDRESS"); v != "" {
		p.accrualAddress = v
	}
	p.jwtSecret = os.Getenv("JWT_SECRET")
	if p.jwtSecret == "" {
		return p, errors.New("JWT_SECRET is not set")
	}

	return p, nil
}
