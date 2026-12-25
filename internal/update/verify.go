package update

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
)

// Artifact is a downloaded release file awaiting verification.
type Artifact struct {
	Name string
	Path string
}

// Verifier checks a downloaded artifact before it can replace the running
// binary. SHA-256 against SHA256SUMS.txt is the current implementation;
// additional verifiers (for example Authenticode) can be chained later.
type Verifier interface {
	Verify(artifact Artifact, checksums []byte) error
}

// ChainVerifier runs each verifier in order and stops at the first failure.
type ChainVerifier []Verifier

func (c ChainVerifier) Verify(artifact Artifact, checksums []byte) error {
	if len(c) == 0 {
		return fmt.Errorf("没有可用的校验器")
	}
	for _, v := range c {
		if v == nil {
			continue
		}
		if err := v.Verify(artifact, checksums); err != nil {
			return err
		}
	}
	return nil
}

// SHA256Verifier checks the artifact digest against a SHA256SUMS.txt body.
type SHA256Verifier struct{}

func (SHA256Verifier) Verify(artifact Artifact, checksums []byte) error {
	want, err := LookupSHA256(checksums, artifact.Name)
	if err != nil {
		return err
	}
	got, err := FileSHA256(artifact.Path)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(got)), []byte(strings.ToLower(want))) != 1 {
		return fmt.Errorf("%s 的 SHA-256 不匹配: 得到 %s, 期望 %s", artifact.Name, got, want)
	}
	return nil
}

// DefaultVerifier is the production verification chain. Signature checks can
// be appended here without changing the download or swap flow.
func DefaultVerifier() Verifier {
	return ChainVerifier{SHA256Verifier{}}
}

// ParseSHA256SUMS parses a SHA256SUMS.txt body. Both "hash  name" and
// "hash *name" forms are accepted.
func ParseSHA256SUMS(data []byte) (map[string]string, error) {
	out := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return nil, fmt.Errorf("SHA256SUMS.txt 行格式无效: %s", line)
		}
		sum := strings.ToLower(fields[0])
		if len(sum) != 64 {
			return nil, fmt.Errorf("SHA256SUMS.txt 哈希长度无效: %s", fields[0])
		}
		if _, err := hex.DecodeString(sum); err != nil {
			return nil, fmt.Errorf("SHA256SUMS.txt 哈希无效: %s", fields[0])
		}
		name := strings.TrimPrefix(fields[1], "*")
		name = strings.TrimPrefix(name, "./")
		if name == "" {
			return nil, fmt.Errorf("SHA256SUMS.txt 缺少文件名")
		}
		out[name] = sum
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("SHA256SUMS.txt 为空")
	}
	return out, nil
}

// LookupSHA256 returns the expected digest for name.
func LookupSHA256(checksums []byte, name string) (string, error) {
	sums, err := ParseSHA256SUMS(checksums)
	if err != nil {
		return "", err
	}
	if sum, ok := sums[name]; ok {
		return sum, nil
	}
	return "", fmt.Errorf("SHA256SUMS.txt 中没有 %s", name)
}

// FileSHA256 returns the hex-encoded SHA-256 digest of path.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
