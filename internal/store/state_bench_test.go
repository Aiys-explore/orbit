package store

import (
	"fmt"
	"orbit/internal/model"
	"orbit/internal/persist"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Synthetic office history, about 3.3 MB with indented JSON. Both paths
// include a synchronized write and atomic replacement.
func BenchmarkSessionStateWrite(b *testing.B) {
	p := persisted{SchemaVersion: persist.CurrentSchemaVersion, Turns: make(map[string][]*model.Turn)}
	for i := 0; i < 50; i++ {
		k := fmt.Sprintf("codex:report-%d", i)
		for j := 0; j < 40; j++ {
			p.Turns[k] = append(p.Turns[k], &model.Turn{ID: fmt.Sprintf("%s-%d", k, j), SessionKey: k, Role: "user", At: 12345, Text: strings.Repeat("报表核对完成。", 72)})
		}
	}
	for _, test := range []struct {
		name  string
		write func(string, any) error
	}{{"indented", persist.WriteJSON}, {"compact", persist.WriteCompactJSON}} {
		b.Run(test.name, func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "state.json")
			b.ReportAllocs()
			for b.Loop() {
				if err := test.write(path, p); err != nil {
					b.Fatal(err)
				}
			}
			f, err := os.Stat(path)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportMetric(float64(f.Size()), "file-bytes")
		})
	}
}
