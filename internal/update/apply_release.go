package update

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ApplyReleaseOptions는 릴리스 채널 업데이트 적용 옵션이다(T7).
type ApplyReleaseOptions struct {
	Repo    string
	Goos    string // 빈 값이면 runtime.GOOS
	Goarch  string // 빈 값이면 runtime.GOARCH
	Token   string // 빈 값이면 ResolveToken()
	Client  *http.Client
	APIBase string // 기본 https://api.github.com(테스트 주입)
	// WorkDir은 다운로드·압축 해제 임시 디렉터리다. 빈 값이면 새 임시 디렉터리를
	// 만들고 성공 여부와 무관하게 정리한다(테스트는 경로를 주입해 검증).
	WorkDir string
	// Target은 교체할 실행 파일 경로다. 빈 값이면 os.Executable().
	Target string
	Stdout io.Writer
	Stderr io.Writer
}

// ApplyRelease는 GitHub Release 에셋을 내려받아 SHA256을 검증한 뒤 실행
// 파일을 원자적으로 교체한다. 실패하면 롤백하고 기존 바이너리를 보존한다.
func ApplyRelease(ctx context.Context, opts ApplyReleaseOptions) error {
	goos, goarch := opts.Goos, opts.Goarch
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	token := opts.Token
	if token == "" {
		token = ResolveToken()
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute} // 대용량 에셋 다운로드
	}

	rel, err := FetchLatestRelease(ctx, client, opts.APIBase, opts.Repo, token)
	if err != nil {
		if errors.Is(err, ErrNoRelease) {
			return fmt.Errorf("릴리스가 없습니다 — channel=commit을 사용하세요")
		}
		return err
	}
	archive, checksums := findReleaseAssets(rel.Assets, goos, goarch)
	if archive == nil {
		return fmt.Errorf("에셋을 찾을 수 없습니다(기대: dev-flow_%s_%s.tar.gz 또는 단일 바이너리) — 사용 가능: %s",
			goos, goarch, assetNames(rel.Assets))
	}
	if checksums == nil {
		return fmt.Errorf("checksums.txt 에셋이 없습니다 — 릴리스 에셋: %s", assetNames(rel.Assets))
	}

	tmpDir := opts.WorkDir
	if tmpDir == "" {
		d, err := os.MkdirTemp("", "dev-flow-update-")
		if err != nil {
			return fmt.Errorf("임시 디렉터리 생성 실패: %w", err)
		}
		tmpDir = d
		defer os.RemoveAll(tmpDir)
	} else if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return fmt.Errorf("작업 디렉터리 생성 실패: %w", err)
	}

	out := func(format string, a ...any) {
		if opts.Stdout != nil {
			fmt.Fprintf(opts.Stdout, format, a...)
		}
	}
	archivePath := filepath.Join(tmpDir, archive.Name)
	checksumPath := filepath.Join(tmpDir, "checksums.txt")
	out("다운로드: %s (%s)\n", archive.Name, humanSize(archive.Size))
	if err := downloadAsset(ctx, client, token, archive.APIURL, archivePath); err != nil {
		return fmt.Errorf("에셋 다운로드 실패(%s): %w", archive.Name, err)
	}
	if err := downloadAsset(ctx, client, token, checksums.APIURL, checksumPath); err != nil {
		return fmt.Errorf("checksums.txt 다운로드 실패: %w", err)
	}

	// SHA256 검증 — 불일치면 중단하고 기존 바이너리를 건드리지 않는다.
	sum, err := fileSHA256(archivePath)
	if err != nil {
		return err
	}
	csData, err := os.ReadFile(checksumPath)
	if err != nil {
		return err
	}
	want, err := parseChecksum(csData, archive.Name)
	if err != nil {
		return err
	}
	if sum != want {
		return fmt.Errorf("SHA256 불일치 — 다운로드한 에셋이 손상되었습니다(want %s, got %s)", want, sum)
	}
	out("SHA256 검증 통과(%s)\n", sum[:12])

	// 압축 해제 — 바이너리 한 파일만 허용한다(경로 탈출 방지).
	binPath := filepath.Join(tmpDir, "verified-binary")
	if err := extractSingleBinary(archivePath, binPath, archive.Name); err != nil {
		return err
	}

	target := opts.Target
	if target == "" {
		target, err = os.Executable()
		if err != nil {
			return fmt.Errorf("실행 파일 경로를 알 수 없습니다: %w", err)
		}
	}
	if opts.Goos != "" && opts.Goos != runtime.GOOS {
		return fmt.Errorf("교차 플랫폼 릴리스 설치는 지원하지 않습니다(대상 %s/%s)", goos, goarch)
	}
	if err := replaceBinary(binPath, target); err != nil {
		return err
	}
	out("업데이트 완료: %s (이전 바이너리는 %s.old 로 백업)\n", target, target)
	return nil
}

// findReleaseAssets은 OS·아키텍처에 맞는 에셋과 checksums.txt를 찾는다.
// tar.gz를 우선하고, 없으면 단일 바이너리(dev-flow_{goos}_{goarch})를 찾는다.
func findReleaseAssets(assets []Asset, goos, goarch string) (archive, checksums *Asset) {
	base := fmt.Sprintf("dev-flow_%s_%s", goos, goarch)
	var raw *Asset
	for i := range assets {
		a := assets[i]
		switch {
		case a.Name == base+".tar.gz":
			archive = &assets[i]
		case a.Name == base:
			raw = &assets[i]
		case a.Name == "checksums.txt":
			checksums = &assets[i]
		}
	}
	if archive == nil {
		archive = raw
	}
	return archive, checksums
}

func assetNames(assets []Asset) string {
	names := make([]string, 0, len(assets))
	for _, a := range assets {
		names = append(names, a.Name)
	}
	if len(names) == 0 {
		return "(없음)"
	}
	return strings.Join(names, ", ")
}

// downloadAsset은 Accept: application/octet-stream으로 에셋을 내려받는다.
// 비공개 저장소는 토큰을 붙여야 한다.
func downloadAsset(ctx context.Context, client *http.Client, token, apiURL, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("User-Agent", "dev-flow-updater")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

func fileSHA256(path string) (string, error) {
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

// parseChecksum은 sha256sum 형식("<hex>  <filename>")에서 항목을 찾는다.
func parseChecksum(data []byte, name string) (string, error) {
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && fields[1] == name {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("checksums.txt에서 %s 항목을 찾지 못했습니다", name)
}

// extractSingleBinary은 아카이브에서 루트의 단일 바이너리만 꺼낸다.
// .tar.gz가 아니면 원본을 단일 바이너리로 간주해 복사한다. 디렉터리·경로
// 탈출 엔트리, 파일 2개 이상은 거부한다.
func extractSingleBinary(archivePath, dest, name string) error {
	if !strings.HasSuffix(name, ".tar.gz") && !strings.HasSuffix(name, ".tgz") {
		data, err := os.ReadFile(archivePath)
		if err != nil {
			return err
		}
		return os.WriteFile(dest, data, 0o755)
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("gzip 해제 실패: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	written := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("tar 항목 읽기 실패: %w", err)
		}
		clean := filepath.Clean(hdr.Name)
		if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
			return fmt.Errorf("경로 탈출 엔트리 거부: %s", hdr.Name)
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("압축 해제는 바이너리 한 파일만 허용합니다(거부된 엔트리: %s)", hdr.Name)
		}
		if written > 0 {
			return fmt.Errorf("압축 해제는 바이너리 한 파일만 허용합니다(%s 외 추가 파일)", clean)
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, tr); err != nil {
			out.Close()
			return fmt.Errorf("바이너리 기록 실패: %w", err)
		}
		out.Close()
		written++
	}
	if written != 1 {
		return errors.New("아카이브에 바이너리 파일이 없습니다")
	}
	return nil
}

// replaceBinary은 검증된 바이너리를 target으로 원자적으로 교체한다.
// 같은 디렉터리 임시 파일 → 기존 파일 .old 백업 → rename. 실패하면 롤백한다.
func replaceBinary(newBin, target string) error {
	dir := filepath.Dir(target)
	base := filepath.Base(target)

	stage := filepath.Join(dir, "."+base+".new")
	binData, err := os.ReadFile(newBin)
	if err != nil {
		return err
	}
	if err := os.WriteFile(stage, binData, 0o755); err != nil {
		return fmt.Errorf("준비 파일 기록 실패: %w — 쓰기 권한이 없으면 sudo로 실행하거나 PREFIX를 조정하세요", err)
	}
	backup := filepath.Join(dir, base+".old")
	if _, err := os.Stat(backup); err == nil {
		_ = os.Remove(backup) // 이전 백업은 덮어쓴다
	}
	if err := os.Rename(target, backup); err != nil {
		_ = os.Remove(stage)
		return fmt.Errorf("기존 바이너리 백업 실패: %w — 쓰기 권한이 없으면 sudo로 실행하세요", err)
	}
	if err := os.Rename(stage, target); err != nil {
		// 롤백 — 백업을 되돌려 기존 바이너리를 보존한다.
		if rbErr := os.Rename(backup, target); rbErr != nil {
			return fmt.Errorf("교체 실패 후 롤백도 실패: %v (백업: %s) — 수동으로 복원하세요", err, backup)
		}
		_ = os.Remove(stage)
		return fmt.Errorf("바이너리 교체 실패(롤백 완료): %w", err)
	}
	return nil
}

func humanSize(n int64) string {
	const kiB = 1024
	switch {
	case n >= kiB*kiB:
		return fmt.Sprintf("%.1fMiB", float64(n)/(kiB*kiB))
	case n >= kiB:
		return fmt.Sprintf("%.1fKiB", float64(n)/kiB)
	}
	return fmt.Sprintf("%dB", n)
}
