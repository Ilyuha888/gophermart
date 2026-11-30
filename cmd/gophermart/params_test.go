// AI-log: written by an agent (Claude) after the owner's metrics-alerting params test; the owner chose the cases and test names.

package main

import (
	"flag"
	"log/slog"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setEnv(t *testing.T, env map[string]string) {
	t.Helper()
	for _, k := range []string{"RUN_ADDRESS", "DATABASE_URI", "ACCRUAL_SYSTEM_ADDRESS", "JWT_SECRET"} {
		v, ok := env[k]
		t.Setenv(k, v)
		if !ok {
			require.NoError(t, os.Unsetenv(k))
		}
	}
}

func TestParseParams_ValidInput_ReturnsParams(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want params
	}{
		{
			name: "defaults",
			env:  map[string]string{"DATABASE_URI": "postgres://env/db", "JWT_SECRET": "s"},
			want: params{runAddress: "localhost:8080", databaseURI: "postgres://env/db", jwtSecret: "s", logLevel: slog.LevelInfo},
		},
		{
			name: "flags only",
			args: []string{"-a", "127.0.0.1:9090", "-d", "postgres://flag/db", "-r", "http://flag:8081", "-log-level", "debug"},
			env:  map[string]string{"JWT_SECRET": "s"},
			want: params{runAddress: "127.0.0.1:9090", databaseURI: "postgres://flag/db", accrualAddress: "http://flag:8081", jwtSecret: "s", logLevel: slog.LevelDebug},
		},
		{
			name: "env RUN_ADDRESS beats flag",
			args: []string{"-a", "127.0.0.1:9090", "-d", "postgres://flag/db"},
			env:  map[string]string{"RUN_ADDRESS": "0.0.0.0:7070", "JWT_SECRET": "s"},
			want: params{runAddress: "0.0.0.0:7070", databaseURI: "postgres://flag/db", jwtSecret: "s"},
		},
		{
			name: "env DATABASE_URI beats flag",
			args: []string{"-d", "postgres://flag/db"},
			env:  map[string]string{"DATABASE_URI": "postgres://env/db", "JWT_SECRET": "s"},
			want: params{runAddress: "localhost:8080", databaseURI: "postgres://env/db", jwtSecret: "s"},
		},
		{
			name: "env ACCRUAL_SYSTEM_ADDRESS beats flag",
			args: []string{"-r", "http://flag:8081", "-d", "postgres://flag/db"},
			env:  map[string]string{"ACCRUAL_SYSTEM_ADDRESS": "http://env:8082", "JWT_SECRET": "s"},
			want: params{runAddress: "localhost:8080", databaseURI: "postgres://flag/db", accrualAddress: "http://env:8082", jwtSecret: "s"},
		},
		{
			name: "env address beats default",
			args: []string{"-d", "postgres://flag/db"},
			env:  map[string]string{"RUN_ADDRESS": "0.0.0.0:7070", "JWT_SECRET": "s"},
			want: params{runAddress: "0.0.0.0:7070", databaseURI: "postgres://flag/db", jwtSecret: "s"},
		},
		{
			name: "empty env vars behave as unset",
			args: []string{"-a", "127.0.0.1:9090", "-d", "postgres://flag/db", "-r", "http://flag:8081"},
			env:  map[string]string{"RUN_ADDRESS": "", "DATABASE_URI": "", "ACCRUAL_SYSTEM_ADDRESS": "", "JWT_SECRET": "s"},
			want: params{runAddress: "127.0.0.1:9090", databaseURI: "postgres://flag/db", accrualAddress: "http://flag:8081", jwtSecret: "s"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setEnv(t, tt.env)

			got, err := parseParams(tt.args)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestParseParams_InvalidInput_ReturnsError(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		wantErr string
	}{
		{name: "missing JWT_SECRET", args: []string{"-d", "postgres://flag/db"}, wantErr: "JWT_SECRET"},
		{name: "empty JWT_SECRET", args: []string{"-d", "postgres://flag/db"}, env: map[string]string{"JWT_SECRET": ""}, wantErr: "JWT_SECRET"},
		{name: "missing DATABASE_URI", env: map[string]string{"JWT_SECRET": "s"}, wantErr: "DATABASE_URI"},
		{name: "empty DATABASE_URI", env: map[string]string{"DATABASE_URI": "", "JWT_SECRET": "s"}, wantErr: "DATABASE_URI"},
		{
			name:    "unknown log level",
			args:    []string{"-log-level", "loud"},
			env:     map[string]string{"JWT_SECRET": "s"},
			wantErr: `invalid value "loud" for flag -log-level`,
		},
		{
			name:    "extra argument",
			args:    []string{"-a", "localhost:9090", "extra"},
			env:     map[string]string{"JWT_SECRET": "s"},
			wantErr: "unexpected arguments: [extra]",
		},
		{
			name:    "unknown flag",
			args:    []string{"-k", "key"},
			env:     map[string]string{"JWT_SECRET": "s"},
			wantErr: "flag provided but not defined: -k",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setEnv(t, tt.env)

			_, err := parseParams(tt.args)

			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestParseParams_Help_ReturnsErrHelp(t *testing.T) {
	_, err := parseParams([]string{"-h"})

	assert.ErrorIs(t, err, flag.ErrHelp)
}
