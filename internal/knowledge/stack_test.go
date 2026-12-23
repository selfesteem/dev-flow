package knowledge

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDetectStack(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"go.mod", "Dockerfile", "docker-compose.yml"} {
		os.WriteFile(filepath.Join(dir, f), nil, 0o644)
	}
	if got := DetectStack(dir); !reflect.DeepEqual(got, []string{"docker", "go"}) {
		t.Fatalf("%v", got)
	}
	if got := DetectStack(t.TempDir()); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	d2 := t.TempDir()
	for _, f := range []string{"composer.json", "package.json", "requirements.txt", "Cargo.toml", "build.gradle.kts", "Gemfile"} {
		os.WriteFile(filepath.Join(d2, f), nil, 0o644)
	}
	want := []string{"java", "node", "php", "python", "ruby", "rust"}
	if got := DetectStack(d2); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
}
