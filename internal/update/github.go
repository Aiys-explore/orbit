package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	DefaultRepo      = "Aiys-explore/orbit"
	DefaultAPIBase   = "https://api.github.com"
	orbitAssetName   = "orbit.exe"
	sumsAssetName    = "SHA256SUMS.txt"
	maxDownloadBytes = 64 << 20
	maxJSONBytes     = 4 << 20
)

// Asset is one GitHub Release file.
type Asset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"browser_download_url"`
	Size        int64  `json:"size"`
}

// Release is a published GitHub Release.
type Release struct {
	Tag        string  `json:"tag_name"`
	Name       string  `json:"name"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	HTMLURL    string  `json:"html_url"`
	Assets     []Asset `json:"assets"`
}

// CheckResult is the outcome of comparing the running version to GitHub.
type CheckResult struct {
	Current         string   `json:"current"`
	Latest          string   `json:"latest,omitempty"`
	Tag             string   `json:"tag,omitempty"`
	Name            string   `json:"name,omitempty"`
	HTMLURL         string   `json:"htmlUrl,omitempty"`
	Prerelease      bool     `json:"prerelease,omitempty"`
	UpdateAvailable bool     `json:"updateAvailable"`
	Release         *Release `json:"-"`
}

// Client talks to the GitHub Releases API.
type Client struct {
	HTTP      *http.Client
	APIBase   string
	Repo      string
	Token     string
	UserAgent string
}

func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (c *Client) apiBase() string {
	if c != nil && strings.TrimSpace(c.APIBase) != "" {
		return strings.TrimRight(c.APIBase, "/")
	}
	return DefaultAPIBase
}

func (c *Client) repo() string {
	if c != nil && strings.TrimSpace(c.Repo) != "" {
		return strings.TrimSpace(c.Repo)
	}
	if env := strings.TrimSpace(os.Getenv("ORBIT_UPDATE_REPO")); env != "" {
		return env
	}
	return DefaultRepo
}

func (c *Client) userAgent() string {
	if c != nil && strings.TrimSpace(c.UserAgent) != "" {
		return c.UserAgent
	}
	return "orbit-updater"
}

func (c *Client) token() string {
	if c != nil && strings.TrimSpace(c.Token) != "" {
		return strings.TrimSpace(c.Token)
	}
	if t := strings.TrimSpace(os.Getenv("ORBIT_GITHUB_TOKEN")); t != "" {
		return t
	}
	return strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
}

func (c *Client) get(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", c.userAgent())
	if tok := c.token(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接 GitHub: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("读取 GitHub 响应失败: %w", err)
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("GitHub 响应过大")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub 返回 HTTP %d", resp.StatusCode)
	}
	return body, nil
}

// ListReleases returns published releases, newest first.
func (c *Client) ListReleases(ctx context.Context) ([]Release, error) {
	url := fmt.Sprintf("%s/repos/%s/releases?per_page=20", c.apiBase(), c.repo())
	body, err := c.get(ctx, url, maxJSONBytes)
	if err != nil {
		return nil, err
	}
	var releases []Release
	if err := json.Unmarshal(body, &releases); err != nil {
		return nil, fmt.Errorf("解析 GitHub Releases 失败: %w", err)
	}
	out := make([]Release, 0, len(releases))
	for _, rel := range releases {
		if rel.Draft {
			continue
		}
		out = append(out, rel)
	}
	return out, nil
}

// LatestRelease picks the newest stable release, or the newest prerelease
// when includePrerelease is set.
func (c *Client) LatestRelease(ctx context.Context, includePrerelease bool) (*Release, error) {
	releases, err := c.ListReleases(ctx)
	if err != nil {
		return nil, err
	}
	var best *Release
	for i := range releases {
		rel := releases[i]
		if rel.Prerelease && !includePrerelease {
			continue
		}
		if _, err := ParseVersion(rel.Tag); err != nil {
			continue
		}
		if best == nil {
			cp := rel
			best = &cp
			continue
		}
		newer, err := IsNewer(best.Tag, rel.Tag)
		if err != nil {
			continue
		}
		if newer {
			cp := rel
			best = &cp
		}
	}
	if best == nil {
		if includePrerelease {
			return nil, fmt.Errorf("没有可用的 GitHub Release")
		}
		return nil, fmt.Errorf("没有可用的稳定版 GitHub Release")
	}
	return best, nil
}

// Check compares current to the latest matching GitHub Release.
func (c *Client) Check(ctx context.Context, current string, includePrerelease bool) (*CheckResult, error) {
	rel, err := c.LatestRelease(ctx, includePrerelease)
	if err != nil {
		return nil, err
	}
	latest := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(rel.Tag), "v"), "V")
	newer, err := IsNewer(current, rel.Tag)
	if err != nil {
		return nil, err
	}
	return &CheckResult{
		Current:         current,
		Latest:          latest,
		Tag:             rel.Tag,
		Name:            rel.Name,
		HTMLURL:         rel.HTMLURL,
		Prerelease:      rel.Prerelease,
		UpdateAvailable: newer,
		Release:         rel,
	}, nil
}

func findAsset(rel *Release, name string) (Asset, error) {
	if rel == nil {
		return Asset{}, fmt.Errorf("Release 为空")
	}
	for _, a := range rel.Assets {
		if a.Name == name {
			if strings.TrimSpace(a.DownloadURL) == "" {
				return Asset{}, fmt.Errorf("Release 资产 %s 缺少下载地址", name)
			}
			return a, nil
		}
	}
	return Asset{}, fmt.Errorf("Release %s 缺少资产 %s", rel.Tag, name)
}

// DownloadAsset saves a release asset to dest.
func (c *Client) DownloadAsset(ctx context.Context, asset Asset, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.DownloadURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("User-Agent", c.userAgent())
	if tok := c.token(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	client := c.httpClient()
	if client.Timeout > 0 && client.Timeout < 2*time.Minute {
		clone := *client
		clone.Timeout = 2 * time.Minute
		client = &clone
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("下载 %s 失败: %w", asset.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载 %s 失败: HTTP %d", asset.Name, resp.StatusCode)
	}
	tmp := dest + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, maxDownloadBytes+1))
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("写入 %s 失败: %w", asset.Name, copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	if n > maxDownloadBytes {
		_ = os.Remove(tmp)
		return fmt.Errorf("%s 超过大小上限", asset.Name)
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
