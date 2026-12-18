package agentlogo

import (
	"bytes"
	"image/png"
	"testing"
)

func TestLogosEmbeddedAndDecodable(t *testing.T) {
	for _, agent := range Agents {
		spec, ok := SpecFor(agent)
		if !ok || spec.File == "" {
			t.Fatalf("%s: missing spec", agent)
		}
		data, ok := PNG(agent)
		if !ok || len(data) == 0 {
			t.Fatalf("%s: missing png", agent)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: decode: %v", agent, err)
		}
		if img.Bounds().Dx() < 128 || img.Bounds().Dy() < 128 {
			t.Fatalf("%s: unexpected size %v", agent, img.Bounds().Size())
		}
	}
	if _, ok := PNG("unknown-agent"); ok {
		t.Fatal("unknown agent should not resolve a logo")
	}
	if _, ok := SpecFor(""); ok {
		t.Fatal("empty agent should not resolve a logo")
	}
	if _, ok := PNG("minimax"); ok {
		t.Fatal("only current agent ids should resolve")
	}
}
