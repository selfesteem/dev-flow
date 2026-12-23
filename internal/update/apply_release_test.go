package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// releaseServer는 에셋 다운로드까지 처리하는 모의 GitHub API 서버다.
func releaseServer(t *testing.T, assets map[string][]byte) (*httptest.Server, *int) {
	t.Helper()
	downloads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/o/r/releases/latest":
			var list []string
			for name := range assets {
				list = append(list, fmt.Sprintf(`{"name":%q,"url":"%s/repos/o/r/assets/%s","size":%d}`, name, srvBase(r), name, len(assets[name])))
			}
			fmt.Fprintf(w, `{"tag_name":"v1.2.3","assets":[%s]}`, strings.Join(list, ","))
		case strings.HasPrefix(r.URL.Path, "/repos/o/r/assets/"):
			name := strings.TrimPrefix(r.URL.Path, "/repos/o/r/assets/")
			data, ok := assets[name]
			if !ok {
				http.NotFound(w, r)
				return
			}
			downloads++
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(data)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &downloads
}

// srvBase는 요청의 스킴·호스트를 돌려준다(에셋 URL을 같은 서버로 향하게).
func srvBase(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// tarGz는 payload를 단일 파일 바이너리 tar.gz로 만든다.
func tarGz(t *testing.T, payload []byte, name string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	hdr := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(payload)), Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func checksumLine(data []byte, name string) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) + "  " + name + "\n"
}

func assetName(ext string) string {
	base := fmt.Sprintf("dev-flow_%s_%s", runtime.GOOS, runtime.GOARCH)
	if ext != "" {
		return base + ext
	}
	return base
}

// 정상 경로: 검증 → 원자적 교체 → .old 백업.
func TestApplyReleaseReplacesBinaryAtomically(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("rename 교체는 Unix 대상")
	}
	archiveName := assetName(".tar.gz")
	archive := tarGz(t, []byte("NEW-BINARY-CONTENT"), "dev-flow")
	assets := map[string][]byte{
		archiveName:     archive,
		"checksums.txt": []byte(checksumLine(archive, archiveName)),
	}
	srv, downloads := releaseServer(t, assets)

	dir := t.TempDir()
	target := filepath.Join(dir, "dev-flow")
	if err := os.WriteFile(target, []byte("OLD"), 0o755); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	err := ApplyRelease(context.Background(), ApplyReleaseOptions{
		Repo: "o/r", Token: "tok", APIBase: srv.URL, Client: srv.Client(),
		WorkDir: filepath.Join(dir, "work"), Target: target, Stdout: &out,
	})
	if err != nil {
		t.Fatalf("ApplyRelease: %v (out=%s)", err, out.String())
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "NEW-BINARY-CONTENT" {
		t.Fatalf("교체 결과 = %q, %v", got, err)
	}
	if fi, err := os.Stat(target); err != nil || fi.Mode()&0o111 == 0 {
		t.Errorf("실행 권한 없음: %v %v", fi, err)
	}
	// .old 백업이 남는다.
	old, err := os.ReadFile(target + ".old")
	if err != nil || string(old) != "OLD" {
		t.Errorf(".old 백업 = %q, %v", old, err)
	}
	if *downloads != 2 {
		t.Errorf("다운로드 수 = %d, want 2(에셋+checksums)", *downloads)
	}
	if !strings.Contains(out.String(), "SHA256 검증 통과") {
		t.Errorf("검증 안내 없음: %q", out.String())
	}
}

// 단일 바이너리 에셋(tar.gz 없음)도 지원한다.
func TestApplyReleaseRawBinaryAsset(t *testing.T) {
	name := assetName("")
	payload := []byte("RAW-BINARY")
	assets := map[string][]byte{
		name:            payload,
		"checksums.txt": []byte(checksumLine(payload, name)),
	}
	srv, _ := releaseServer(t, assets)

	dir := t.TempDir()
	target := filepath.Join(dir, "dev-flow")
	os.WriteFile(target, []byte("OLD"), 0o755)

	if err := ApplyRelease(context.Background(), ApplyReleaseOptions{
		Repo: "o/r", Token: "tok", APIBase: srv.URL, Client: srv.Client(),
		WorkDir: filepath.Join(dir, "w"), Target: target,
	}); err != nil {
		t.Fatalf("ApplyRelease(raw): %v", err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "RAW-BINARY" {
		t.Errorf("교체 결과 = %q", got)
	}
}

// 체크섬 불일치 — 기존 바이너리가 바뀌지 않는다.
func TestApplyReleaseChecksumMismatch(t *testing.T) {
	archiveName := assetName(".tar.gz")
	archive := tarGz(t, []byte("TAMPERED"), "dev-flow")
	assets := map[string][]byte{
		archiveName:     archive,
		"checksums.txt": []byte(strings.Repeat("0", 64) + "  " + archiveName + "\n"),
	}
	srv, _ := releaseServer(t, assets)

	dir := t.TempDir()
	target := filepath.Join(dir, "dev-flow")
	os.WriteFile(target, []byte("OLD"), 0o755)

	err := ApplyRelease(context.Background(), ApplyReleaseOptions{
		Repo: "o/r", Token: "tok", APIBase: srv.URL, Client: srv.Client(),
		WorkDir: filepath.Join(dir, "w"), Target: target,
	})
	if err == nil || !strings.Contains(err.Error(), "SHA256 불일치") {
		t.Fatalf("불일치 에러: %v", err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "OLD" {
		t.Errorf("기존 바이너리가 바뀜: %q", got)
	}
}

// 맞는 에셋이 없으면 중단한다.
func TestApplyReleaseNoMatchingAsset(t *testing.T) {
	assets := map[string][]byte{"dev-flow_other_os.tar.gz": []byte("x")}
	srv, _ := releaseServer(t, assets)

	dir := t.TempDir()
	target := filepath.Join(dir, "dev-flow")
	os.WriteFile(target, []byte("OLD"), 0o755)

	err := ApplyRelease(context.Background(), ApplyReleaseOptions{
		Repo: "o/r", Token: "tok", APIBase: srv.URL, Client: srv.Client(),
		WorkDir: filepath.Join(dir, "w"), Target: target,
	})
	if err == nil || !strings.Contains(err.Error(), "에셋을 찾을 수 없습니다") {
		t.Fatalf("에셋 없음 에러: %v", err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "OLD" {
		t.Errorf("기존 바이너리가 바뀜: %q", got)
	}
}

// checksums.txt가 없으면 중단한다.
func TestApplyReleaseNoChecksumsAsset(t *testing.T) {
	assets := map[string][]byte{assetName(".tar.gz"): tarGz(t, []byte("x"), "dev-flow")}
	srv, _ := releaseServer(t, assets)

	err := ApplyRelease(context.Background(), ApplyReleaseOptions{
		Repo: "o/r", Token: "tok", APIBase: srv.URL, Client: srv.Client(),
		WorkDir: t.TempDir(), Target: filepath.Join(t.TempDir(), "dev-flow"),
	})
	if err == nil || !strings.Contains(err.Error(), "checksums.txt") {
		t.Fatalf("checksums 없음 에러: %v", err)
	}
}

// 릴리스가 없으면(404) commit 채널 안내와 함께 중단한다.
func TestApplyReleaseNoRelease(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()

	err := ApplyRelease(context.Background(), ApplyReleaseOptions{
		Repo: "o/r", APIBase: srv.URL, Client: srv.Client(),
		WorkDir: t.TempDir(), Target: filepath.Join(t.TempDir(), "dev-flow"),
	})
	if err == nil || !strings.Contains(err.Error(), "릴리스가 없습니다 — channel=commit") {
		t.Fatalf("릴리스 없음 에러: %v", err)
	}
}

// 경로 탈출 엔트리가 있는 아카이브는 거부한다.
func TestExtractSingleBinaryRejectsPathTraversal(t *testing.T) {
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	hdr := &tar.Header{Name: "../evil", Mode: 0o755, Size: 3, Typeflag: tar.TypeReg}
	tw.WriteHeader(hdr)
	tw.Write([]byte("bad"))
	tw.Close()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	gz.Write(raw.Bytes())
	gz.Close()

	dir := t.TempDir()
	archive := filepath.Join(dir, "a.tar.gz")
	os.WriteFile(archive, buf.Bytes(), 0o644)

	if err := extractSingleBinary(archive, filepath.Join(dir, "out"), "a.tar.gz"); err == nil {
		t.Fatal("경로 탈출이 통과됨")
	} else if !strings.Contains(err.Error(), "경로 탈출") {
		t.Errorf("에러 메시지: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "evil")); !os.IsNotExist(err) {
		t.Error("탈출 경로에 파일이 생성됨")
	}
}

// 파일 2개 이상의 아카이브는 거부한다.
func TestExtractSingleBinaryRejectsMultipleFiles(t *testing.T) {
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	for _, name := range []string{"a", "b"} {
		hdr := &tar.Header{Name: name, Mode: 0o755, Size: 1, Typeflag: tar.TypeReg}
		tw.WriteHeader(hdr)
		tw.Write([]byte("x"))
	}
	tw.Close()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	gz.Write(raw.Bytes())
	gz.Close()

	dir := t.TempDir()
	archive := filepath.Join(dir, "a.tar.gz")
	os.WriteFile(archive, buf.Bytes(), 0o644)

	err := extractSingleBinary(archive, filepath.Join(dir, "out"), "a.tar.gz")
	if err == nil || !strings.Contains(err.Error(), "한 파일만 허용") {
		t.Fatalf("다중 파일 에러: %v", err)
	}
}

func TestParseChecksum(t *testing.T) {
	data := []byte("1111  other.txt\n" + strings.Repeat("ab", 32) + "  dev-flow_linux_amd64.tar.gz\n")
	want := strings.Repeat("ab", 32)
	got, err := parseChecksum(data, "dev-flow_linux_amd64.tar.gz")
	if err != nil || got != want {
		t.Errorf("parseChecksum = %q, %v", got, err)
	}
	if _, err := parseChecksum(data, "missing.bin"); err == nil {
		t.Error("없는 항목인데 에러 없음")
	}
}

func TestFindReleaseAssets(t *testing.T) {
	assets := []Asset{
		{Name: "dev-flow_linux_amd64.tar.gz"},
		{Name: "dev-flow_darwin_arm64.tar.gz"},
		{Name: "checksums.txt"},
	}
	archive, checksums := findReleaseAssets(assets, "linux", "amd64")
	if archive == nil || archive.Name != "dev-flow_linux_amd64.tar.gz" {
		t.Errorf("archive = %+v", archive)
	}
	if checksums == nil || checksums.Name != "checksums.txt" {
		t.Errorf("checksums = %+v", checksums)
	}

	// tar.gz가 없으면 단일 바이너리로 폴백.
	raw := []Asset{{Name: "dev-flow_linux_amd64"}, {Name: "checksums.txt"}}
	archive, _ = findReleaseAssets(raw, "linux", "amd64")
	if archive == nil || archive.Name != "dev-flow_linux_amd64" {
		t.Errorf("raw archive = %+v", archive)
	}

	archive, _ = findReleaseAssets(assets, "windows", "386")
	if archive != nil {
		t.Errorf("매칭 없음 = %+v, want nil", archive)
	}
}

func TestHumanSize(t *testing.T) {
	if got := humanSize(512); got != "512B" {
		t.Errorf("512 → %q", got)
	}
	if got := humanSize(2048); got != "2.0KiB" {
		t.Errorf("2048 → %q", got)
	}
}
