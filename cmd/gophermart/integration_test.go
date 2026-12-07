// AI-log: written by an agent (Claude) from the owner's design; the owner chose the file, the test name, the scenario, the two processes, the skips and the exit code check.

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Ilyuha888/gophermart/internal/pgtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type process struct {
	cmd *exec.Cmd
	// out and err are complete once exited is closed.
	out    bytes.Buffer
	err    error
	exited chan struct{}
}

// startProcess returns once addr accepts connections. If another process takes the port after
// freeAddr, ours exits and the test fails, here or on an answer that is not ours.
func startProcess(t *testing.T, addr, name string, args ...string) *process {
	t.Helper()
	p := &process{cmd: exec.Command(name, args...), exited: make(chan struct{})}
	p.cmd.Stdout, p.cmd.Stderr = &p.out, &p.out
	require.NoError(t, p.cmd.Start())
	go func() {
		p.err = p.cmd.Wait()
		close(p.exited)
	}()
	t.Cleanup(func() {
		// Kill fails only for a process that has already exited.
		_ = p.cmd.Process.Kill()
		<-p.exited
		if t.Failed() {
			t.Logf("%s:\n%s", name, p.out.String())
		}
	})

	deadline := time.After(15 * time.Second)
	for {
		conn, err := net.Dial("tcp", addr)
		select {
		case <-p.exited:
			require.Fail(t, "exited before it listened", name)
		case <-deadline:
			require.Fail(t, "does not listen", "%s on %s: %v", name, addr, err)
		case <-time.After(50 * time.Millisecond):
		}
		if err == nil {
			_ = conn.Close()
			return p
		}
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "localhost:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().String()
}

func send(ctx context.Context, client *http.Client, method, url, contentType, body string) (int, string, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Content-Type", contentType)
	res, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(res.Body)
	return res.StatusCode, string(answer), err
}

func buildService(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "gophermart")
	out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".").CombinedOutput()
	require.NoError(t, err, "%s", out)
	return bin
}

func TestRun_OrderPaysForWithdrawal(t *testing.T) {
	dsn := pgtest.NewDatabaseDSN(t)
	accrualBin := filepath.Join("..", "accrual", fmt.Sprintf("accrual_%s_%s", runtime.GOOS, runtime.GOARCH))
	if _, err := os.Stat(accrualBin); errors.Is(err, fs.ErrNotExist) {
		t.Skipf("no accrual binary %s", accrualBin)
	}
	// Both processes inherit the environment, where a variable wins over the flag.
	setEnv(t, map[string]string{"JWT_SECRET": "integration-test"})

	bin := buildService(t)
	accrualAddr := freeAddr(t)
	accrualURL := fmt.Sprintf("http://%s", accrualAddr)
	startProcess(t, accrualAddr, accrualBin, "-a", accrualAddr)
	addr := freeAddr(t)
	service := startProcess(t, addr, bin, "-a", addr, "-d", dsn, "-r", accrualURL)

	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	call := func(wantStatus int, method, url, contentType, body string) string {
		t.Helper()
		status, answer, err := send(t.Context(), client, method, url, contentType, body)
		require.NoError(t, err)
		require.Equal(t, wantStatus, status, "%s %s: %s", method, url, answer)
		return answer
	}
	const jsonType = "application/json"
	api := "http://" + addr + "/api/user"

	// SPECIFICATION.md does not describe these two calls; the course binary needs them to know an order.
	call(http.StatusOK, http.MethodPost, accrualURL+"/api/goods", jsonType,
		`{"match":"Bork","reward":10,"reward_type":"%"}`)
	call(http.StatusAccepted, http.MethodPost, accrualURL+"/api/orders", jsonType,
		`{"order":"12345678903","goods":[{"description":"Bork kettle","price":7000.55}]}`)

	call(http.StatusOK, http.MethodPost, api+"/register", jsonType, `{"login":"ann","password":"pw"}`)
	call(http.StatusAccepted, http.MethodPost, api+"/orders", "text/plain", "12345678903")
	require.Eventually(t, func() bool {
		status, answer, err := send(t.Context(), client, http.MethodGet, api+"/orders", "", "")
		return err == nil && status == http.StatusOK && strings.Contains(answer, `"status":"PROCESSED"`)
	}, 15*time.Second, 100*time.Millisecond, "the order is never PROCESSED")

	assert.JSONEq(t, `{"current":700.06,"withdrawn":0}`, call(http.StatusOK, http.MethodGet, api+"/balance", "", ""))
	call(http.StatusOK, http.MethodPost, api+"/balance/withdraw", jsonType, `{"order":"2377225624","sum":42.5}`)
	assert.JSONEq(t, `{"current":657.56,"withdrawn":42.5}`, call(http.StatusOK, http.MethodGet, api+"/balance", "", ""))

	var withdrawals []struct {
		Order string  `json:"order"`
		Sum   float64 `json:"sum"`
	}
	answer := call(http.StatusOK, http.MethodGet, api+"/withdrawals", "", "")
	require.NoError(t, json.Unmarshal([]byte(answer), &withdrawals))
	require.Len(t, withdrawals, 1)
	assert.Equal(t, "2377225624", withdrawals[0].Order)
	assert.Equal(t, 42.5, withdrawals[0].Sum)

	require.NoError(t, service.cmd.Process.Signal(os.Interrupt))
	select {
	case <-service.exited:
		assert.NoError(t, service.err, "exit code after SIGINT")
	case <-time.After(15 * time.Second):
		require.Fail(t, "still running after SIGINT")
	}
}

func TestRun_HalfHeader_ConnectionClosed(t *testing.T) {
	dsn := pgtest.NewDatabaseDSN(t)
	setEnv(t, map[string]string{"JWT_SECRET": "integration-test"})
	addr := freeAddr(t)
	// Nothing is asked of the accrual system: there are no orders.
	startProcess(t, addr, buildService(t), "-a", addr, "-d", dsn, "-r", freeAddr(t))

	conn, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	defer conn.Close()
	_, err = io.WriteString(conn, "GET /api/user/orders HTTP/1.1\r\nHost: ")
	require.NoError(t, err)

	// Longer than the server waits for a header, shorter than for a whole request.
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(8*time.Second)))
	_, err = io.ReadAll(conn)

	assert.NoError(t, err, "the server still holds the connection")
}
