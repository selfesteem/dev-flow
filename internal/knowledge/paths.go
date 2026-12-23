// Package knowledge holds path resolution, stack detection, search rules,
// and prompt formatting for past knowledge (the rag store).
package knowledge

import (
	"path/filepath"

	"github.com/selfesteem/dev-flow/internal/config"
)

// ProjectDBPath는 프로젝트별 지식 저장소 경로(프로젝트 루트 기준)다.
func ProjectDBPath() string { return config.DataDir + "/knowledge.db" }

// GlobalDBPath는 공통 지식 저장소 경로다.
func GlobalDBPath() string { return filepath.Join(config.GlobalConfigDir(), "knowledge.db") }
