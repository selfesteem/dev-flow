package knowledge

import (
	"os"
	"path/filepath"
	"sort"
)

// stackMarkers는 루트 파일명 → 스택 태그 매핑이다(확장 지점).
var stackMarkers = map[string]string{
	"go.mod":             "go",
	"composer.json":      "php",
	"package.json":       "node",
	"pyproject.toml":     "python",
	"requirements.txt":   "python",
	"Cargo.toml":         "rust",
	"pom.xml":            "java",
	"build.gradle":       "java",
	"build.gradle.kts":   "java",
	"Dockerfile":         "docker",
	"docker-compose.yml": "docker",
	"compose.yaml":       "docker",
	"Gemfile":            "ruby",
}

// DetectStack은 dir 루트의 표지 파일로 스택 태그를 감지한다(정렬·중복 제거).
func DetectStack(dir string) []string {
	seen := map[string]bool{}
	out := []string{}
	for file, tag := range stackMarkers {
		if seen[tag] {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, file)); err == nil {
			seen[tag] = true
			out = append(out, tag)
		}
	}
	sort.Strings(out)
	return out
}
