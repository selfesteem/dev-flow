package update

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
)

// CheckState는 마지막 버전 확인 결과의 캐시다(T4). 전역 설정과 같은 규칙의
// 경로(~/.config/dev-flow/update-check.json)에 저장한다.
type CheckState struct {
	CheckedAt       time.Time `json:"checkedAt"`
	Current         string    `json:"current"`
	Latest          string    `json:"latest"`
	Status          string    `json:"status"`
	Source          string    `json:"source"`
	UpdateAvailable bool      `json:"updateAvailable"`
}

// CachePath는 캐시 파일 경로다.
func CachePath() string {
	return filepath.Join(config.GlobalConfigDir(), "update-check.json")
}

// LoadCache는 저장된 확인 결과를 읽는다. 파일이 없으면 빈 상태와 nil을
// 반환한다(첫 확인). 파손된 파일은 에러를 반환한다 — 호출자는 에러를
// '캐시 무시'로 취급하면 된다.
func LoadCache() (CheckState, error) {
	data, err := os.ReadFile(CachePath())
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return CheckState{}, nil
		}
		return CheckState{}, err
	}
	var s CheckState
	if err := json.Unmarshal(data, &s); err != nil {
		return CheckState{}, err
	}
	return s, nil
}

// SaveCache는 확인 결과를 원자적으로(tmp → rename) 기록한다.
func SaveCache(s CheckState) error {
	path := CachePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Fresh는 마지막 확인이 intervalHours 안에 있었는지 반환한다.
// 유효기간 안에서는 네트워크·git 호출을 하지 않는다.
func (s CheckState) Fresh(intervalHours int) bool {
	if s.CheckedAt.IsZero() || intervalHours <= 0 {
		return false
	}
	return time.Since(s.CheckedAt) < time.Duration(intervalHours)*time.Hour
}

// ResultToState는 확인 결과를 캐시 형태로 변환한다.
func ResultToState(res CheckResult) CheckState {
	return CheckState{
		CheckedAt:       res.CheckedAt,
		Current:         res.Current,
		Latest:          res.Latest,
		Status:          res.Status,
		Source:          res.Source,
		UpdateAvailable: res.UpdateAvailable,
	}
}
