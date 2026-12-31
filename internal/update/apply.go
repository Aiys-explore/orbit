package update

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// PrepareOptions controls download and verification. The running executable
// is not touched until Swap.
type PrepareOptions struct {
	Current    string
	ExePath    string
	Force      bool
	Prerelease bool
	Activity   Activity
	Client     *Client
	Verifier   Verifier
}

// Prepared is a verified staged binary ready to swap into ExePath.
type Prepared struct {
	Check     *CheckResult
	Staged    string
	SumsPath  string
	AssetName string
}

// Prepare downloads the latest orbit.exe, verifies it, and writes it next to
// the current executable. The running binary is left untouched.
func Prepare(ctx context.Context, opts PrepareOptions) (*Prepared, error) {
	if err := CheckSafe(opts.Activity, opts.Force); err != nil {
		return nil, err
	}
	client := opts.Client
	if client == nil {
		client = &Client{}
	}
	check, err := client.Check(ctx, opts.Current, opts.Prerelease)
	if err != nil {
		return nil, err
	}
	if !check.UpdateAvailable {
		return &Prepared{Check: check}, nil
	}
	if opts.ExePath == "" {
		return nil, fmt.Errorf("无法确定 orbit.exe 路径")
	}
	exeAsset, err := findAsset(check.Release, orbitAssetName)
	if err != nil {
		return nil, err
	}
	sumsAsset, err := findAsset(check.Release, sumsAssetName)
	if err != nil {
		return nil, err
	}

	sumsFile, err := os.CreateTemp("", "orbit-SHA256SUMS-*.txt")
	if err != nil {
		return nil, err
	}
	sumsPath := sumsFile.Name()
	_ = sumsFile.Close()
	if err := client.DownloadAsset(ctx, sumsAsset, sumsPath); err != nil {
		_ = os.Remove(sumsPath)
		return nil, err
	}
	sums, err := os.ReadFile(sumsPath)
	if err != nil {
		_ = os.Remove(sumsPath)
		return nil, err
	}
	// A helper may still be waiting for the old daemon to exit. Never reuse
	// a different update's verified pathname during that handoff.
	tmp, err := os.CreateTemp(filepath.Dir(opts.ExePath), filepath.Base(opts.ExePath)+".*.new")
	if err != nil {
		_ = os.Remove(sumsPath)
		return nil, err
	}
	staged := tmp.Name()
	_ = tmp.Close()
	if err := client.DownloadAsset(ctx, exeAsset, staged); err != nil {
		_ = os.Remove(staged)
		_ = os.Remove(sumsPath)
		return nil, err
	}
	verifier := opts.Verifier
	if verifier == nil {
		verifier = DefaultVerifier()
	}
	if err := verifier.Verify(Artifact{Name: orbitAssetName, Path: staged}, sums); err != nil {
		_ = os.Remove(staged)
		_ = os.Remove(sumsPath)
		return nil, err
	}
	return &Prepared{Check: check, Staged: staged, SumsPath: sumsPath, AssetName: orbitAssetName}, nil
}

// CleanupPrepared removes leftover download files.
func CleanupPrepared(p *Prepared) {
	if p == nil {
		return
	}
	if p.Staged != "" {
		_ = os.Remove(p.Staged)
		_ = os.Remove(p.Staged + ".part")
	}
	if p.SumsPath != "" {
		_ = os.Remove(p.SumsPath)
	}
}

// Commit swaps the verified staged binary into exePath.
func Commit(exePath string, prepared *Prepared) (Backup, error) {
	if prepared == nil || prepared.Staged == "" {
		return Backup{}, fmt.Errorf("没有已校验的更新文件")
	}
	backup, err := Swap(exePath, prepared.Staged)
	if err != nil {
		return Backup{}, err
	}
	if prepared.SumsPath != "" {
		_ = os.Remove(prepared.SumsPath)
	}
	return backup, nil
}
