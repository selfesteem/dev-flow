package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRAGConfigDefaults(t *testing.T) {
	r := DefaultConfig().RAG
	want := RAGConfig{Enabled: true, MinScore: 0.3, MaxChars: 4000,
		Embedding: EmbeddingConfig{Enabled: false, BaseURL: "http://localhost:11434/v1", Model: "bge-m3", APIKeyEnv: "", TimeoutMs: 3000}}
	if r != want {
		t.Fatalf("got %+v want %+v", r, want)
	}
}

func TestCuratorDefaultAgent(t *testing.T) {
	a, ok := DefaultConfig().Agents["curator"]
	if !ok || a.Name != "Claude Code" || a.Cmd != "claude" {
		t.Fatalf("curator: %+v", a)
	}
	// Curator 는 도구를 쓰지 않으므로 권한 우회 플래그가 없다(M6).
	if len(a.Args) != 2 || a.Args[0] != "--print" || a.Args[1] != "{prompt}" {
		t.Fatalf("args: %v", a.Args)
	}
}

func writeLocal(t *testing.T, body string) {
	t.Helper()
	if err := os.MkdirAll(DataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(DataDir, "config.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRAGPartialMerge(t *testing.T) {
	chdirTemp(t)
	writeLocal(t, `{"rag":{"maxChars":1000}}`)
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RAG.MaxChars != 1000 || !cfg.RAG.Enabled || cfg.RAG.Embedding.Model != "bge-m3" {
		t.Fatalf("%+v", cfg.RAG)
	}

	writeLocal(t, `{"rag":{"embedding":{"enabled":true}}}`)
	cfg, err = LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	e := cfg.RAG.Embedding
	if !e.Enabled || e.BaseURL != "http://localhost:11434/v1" || e.TimeoutMs != 3000 || cfg.RAG.MaxChars != 4000 {
		t.Fatalf("%+v", cfg.RAG)
	}
}

// 위자드가 예전에 쓰던 "rag":{"enabled":false,"minScore":0,"maxChars":0,...,"timeoutMs":0}
// 같은 0 값은 로드 시 정규화된다(C1).
func TestRAGLoadNormalizesZeroNumbers(t *testing.T) {
	chdirTemp(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	writeLocal(t, `{"rag":{"enabled":true,"minScore":-1,"maxChars":0,"embedding":{"enabled":true,"baseURL":"http://x/v1","model":"m","timeoutMs":0}}}`)
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	r := cfg.RAG
	if r.MaxChars != 4000 || r.Embedding.TimeoutMs != 3000 || r.MinScore != 0 || !r.Embedding.Enabled {
		t.Fatalf("not normalized: %+v", r)
	}
	// 켜졌는데 baseURL/model 이 비면 임베딩만 끈다.
	writeLocal(t, `{"rag":{"embedding":{"enabled":true,"baseURL":"","model":"m"}}}`)
	if cfg, err = LoadConfig(); err != nil || cfg.RAG.Embedding.Enabled {
		t.Fatalf("empty baseURL must disable embedding: %+v %v", cfg.RAG, err)
	}
	writeLocal(t, `{"rag":{"embedding":{"enabled":true,"model":" "}}}`)
	if cfg, err = LoadConfig(); err != nil || cfg.RAG.Embedding.Enabled || !cfg.RAG.Enabled {
		t.Fatalf("empty model must disable embedding only: %+v %v", cfg.RAG, err)
	}
}
