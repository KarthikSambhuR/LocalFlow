package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestLocalIndicGraphs(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node is needed to generate the tiny ONNX test graphs")
	}
	root := t.TempDir()
	generator, err := filepath.Abs("testdata/indic/generate.cjs")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", generator)
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture generation: %v, %s", err, output)
	}
	if err := InitONNXEnvironment(); err != nil {
		t.Fatal(err)
	}
	defer DestroyONNXEnvironment()
	defer FreeIndicTranscribeSessions()
	for _, dir := range []string{"q4", "int8", "fp"} {
		t.Run(dir, func(t *testing.T) {
			if err := LoadIndicTranscribeSessions(filepath.Join(root, dir), dir); err != nil {
				t.Fatal(err)
			}
			s, err := TranscribeIndicTranscribe(make([]float32, 4000), Config{IndicTranscribeMode: "multilingual"})
			if err != nil || s != "test" {
				t.Fatal(s, err)
			}
		})
	}
}
