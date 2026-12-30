package server

import (
	"context"
	"encoding/json"
	"orbit/internal/acp"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkQualityLive(t *testing.T) {
	path := os.Getenv("ORBIT_QUALITY_DATA")
	if path == "" {
		t.Skip("opt-in sanitized local replay")
	}
	data, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	var input []judgeLine
	if json.Unmarshal(data, &input) != nil || len(input) < 1 || len(input) > 24 {
		t.Fatal("invalid replay")
	}
	for _, m := range []string{"astra", "flash"} {
		t.Run(m, func(t *testing.T) {
			t.Parallel()
			dest := filepath.Join(filepath.Dir(path), filepath.Base(path)+"."+m)
			f, e := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			start := time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), 210*time.Second)
			defer cancel()
			var out, actual string
			if m == "astra" {
				actual = "gpt-6.3-astra"
				out, e = runJudgeAt(ctx, actual, "low", input)
			} else {
				out, actual, e = miniJudgeReply(acp.WithEffort(ctx, "low"), nil, "custom_provider:magpie/zcode~GLM-5.3-Flash", input)
			}
			elapsed := time.Since(start).Seconds()
			if e != nil {
				t.Fatal(e)
			}
			json.NewEncoder(f).Encode(map[string]any{"model": actual, "seconds": elapsed, "out": out})
			res, e := validateJudge(out, len(input))
			if e != nil {
				t.Fatal(e)
			}
			t.Log(m, len(res.Works), elapsed)
		})
	}
}
