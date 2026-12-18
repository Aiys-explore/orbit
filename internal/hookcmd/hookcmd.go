package hookcmd

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"orbit/internal/config"
	"orbit/internal/procchain"
)

// Run executes the hook shim: read stdin, POST to the local daemon, print its
// response. Any failure prints {} and exits 0 so the agent's hook never fails
// closed because the daemon is down.
func Run(agent string) int {
	data, err := io.ReadAll(io.LimitReader(os.Stdin, 8<<20))
	if err != nil {
		data = nil
	}
	info, err := config.ReadDaemonInfo()
	if err != nil {
		os.Stdout.WriteString("{}")
		return 0
	}
	endpoint := info.URL + "/api/hooks/" + url.PathEscape(agent)
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		os.Stdout.WriteString("{}")
		return 0
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Orbit-Token", info.Token)
	if chain := procchain.Parents(os.Getpid()); len(chain) > 0 {
		parts := make([]string, 0, len(chain))
		for _, pid := range chain {
			parts = append(parts, strconv.Itoa(pid))
		}
		req.Header.Set("X-Orbit-Process-Chain", strings.Join(parts, ","))
	}
	transport := &http.Transport{
		DialContext: (&net.Dialer{Timeout: 1500 * time.Millisecond}).DialContext,
	}
	client := &http.Client{Transport: transport}
	resp, err := client.Do(req)
	if err != nil {
		os.Stdout.WriteString("{}")
		return 0
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if len(bytes.TrimSpace(body)) == 0 {
		body = []byte("{}")
	}
	os.Stdout.Write(body)
	return 0
}
