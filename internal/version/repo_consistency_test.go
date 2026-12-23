package version

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// findRepoRoot는 현재 작업 디렉터리에서 위로 올라가 go.mod가 있는 저장소 루트를 찾는다.
// 루트를 못 찾으면 테스트를 실패시킨다(건너뛰지 않는다) — 이 테스트의 전제는
// 저장소 파일(go.mod·README·install.sh)이 존재하는 것이기 때문이다.
func findRepoRoot(t *testing.T) string {
	t.Helper()

	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for dir := wd; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("go.mod를 찾을 수 없음(cwd=%s) — 저장소 루트에서 실행하세요", wd)
		}
	}
}

// TestModulePathMatchesRepo는 go.mod 모듈 경로가 공개 저장소 주소(github.com/<Repo>)와
// 일치하는지 확인한다. Repo를 바꾸면 모듈 경로도 함께 옮겨야 한다.
func TestModulePathMatchesRepo(t *testing.T) {
	root := findRepoRoot(t)

	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatalf("go.mod 읽기 실패: %v", err)
	}
	want := "module github.com/" + Repo
	found := false
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "module ") {
			if strings.TrimSpace(line) != want {
				t.Errorf("go.mod 모듈 경로 = %q, want %q (version.Repo=%q)", strings.TrimSpace(line), want, Repo)
			}
			found = true
			break
		}
	}
	if !found {
		t.Errorf("go.mod에 module 지시어가 없음 — want %q", want)
	}
}

// TestReadmeCloneURLMatchesRepo는 두 README의 clone URL이 version.Repo를 가리키는지
// 확인한다. 공개 저장소 주소가 바뀌면 문서 안내도 같이 갱신되어야 한다.
func TestReadmeCloneURLMatchesRepo(t *testing.T) {
	root := findRepoRoot(t)

	want := "https://github.com/" + Repo + ".git"
	for _, name := range []string{"README.md", "README.ko.md"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatalf("%s 읽기 실패: %v", name, err)
		}
		if !strings.Contains(string(data), want) {
			t.Errorf("%s에 clone URL %q 없음 — version.Repo와 불일치", name, want)
		}
	}
}

// TestReadmeConfigExampleRepoMatchesRepo는 README.ko.md의 update 설정 예시가
// 기본 저장소(version.Repo)와 같은 값을 안내하는지 확인한다.
func TestReadmeConfigExampleRepoMatchesRepo(t *testing.T) {
	root := findRepoRoot(t)

	data, err := os.ReadFile(filepath.Join(root, "README.ko.md"))
	if err != nil {
		t.Fatalf("README.ko.md 읽기 실패: %v", err)
	}
	want := `"repo": "` + Repo + `"`
	if !strings.Contains(string(data), want) {
		t.Errorf("README.ko.md 설정 예시에 %q 없음 — version.Repo와 불일치", want)
	}
}

// TestInstallScriptVersionPkgMatchesRepo는 install.sh의 ldflags 주입 경로가
// 모듈 경로(github.com/<Repo>/internal/version)와 일치하는지 확인한다.
// Repo가 바뀌면 install.sh의 VERSION_PKG도 갱신되어야 한다.
func TestInstallScriptVersionPkgMatchesRepo(t *testing.T) {
	root := findRepoRoot(t)

	data, err := os.ReadFile(filepath.Join(root, "install.sh"))
	if err != nil {
		t.Fatalf("install.sh 읽기 실패: %v", err)
	}
	want := "github.com/" + Repo + "/internal/version"
	if !strings.Contains(string(data), want) {
		t.Errorf("install.sh VERSION_PKG에 %q 없음 — version.Repo와 불일치", want)
	}
}
