package usage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// DefaultOpenCodeDB는 opencode 데이터베이스 경로다($XDG_DATA_HOME/opencode/opencode.db,
// 없으면 ~/.local/share/opencode/opencode.db — opencode는 macOS에서도 XDG 경로를 쓴다).
// opencode와 같이 OPENCODE_DB 환경변수(절대 경로 또는 데이터 폴더 기준 파일명)를 따른다.
func DefaultOpenCodeDB() string {
	dataDir := ""
	if v := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); v != "" {
		dataDir = filepath.Join(v, "opencode")
	} else if home, err := os.UserHomeDir(); err == nil {
		dataDir = filepath.Join(home, ".local", "share", "opencode")
	}
	if v := strings.TrimSpace(os.Getenv("OPENCODE_DB")); v != "" && v != ":memory:" {
		if filepath.IsAbs(v) {
			return v
		}
		if dataDir != "" {
			return filepath.Join(dataDir, v)
		}
	}
	if dataDir == "" {
		return ""
	}
	return filepath.Join(dataDir, "opencode.db")
}

// openCodeMessage는 메시지 data JSON이다. 1.x(message 테이블)는 role·modelID·providerID를,
// 2.x(session_message 테이블)는 type 열과 model{id, providerID}를 쓴다 — 두 형식을 함께 받는다.
type openCodeMessage struct {
	Role       string `json:"role"`
	ModelID    string `json:"modelID"`
	ProviderID string `json:"providerID"`
	Model      *struct {
		ID         string `json:"id"`
		ProviderID string `json:"providerID"`
	} `json:"model"`
	Cost   float64 `json:"cost"`
	Tokens *struct {
		Input     int64 `json:"input"`
		Output    int64 `json:"output"`
		Reasoning int64 `json:"reasoning"`
		Cache     struct {
			Read  int64 `json:"read"`
			Write int64 `json:"write"`
		} `json:"cache"`
	} `json:"tokens"`
}

func (m openCodeMessage) model() string {
	model, provider := m.ModelID, m.ProviderID
	if m.Model != nil && m.Model.ID != "" {
		model, provider = m.Model.ID, m.Model.ProviderID
	}
	if provider != "" && model != "" {
		return provider + "/" + model
	}
	return model
}

// openCodeSchema는 버전별 저장 형식이다.
type openCodeSchema struct {
	name  string
	query string // 인자: 시작 ms, 종료 ms, cwd, cwd 대안. 결과: data, session_id, parent_id, type
}

var (
	// 1.x: session·message 테이블, 메시지 종류는 data.role.
	openCodeSchemaV1 = openCodeSchema{name: "v1", query: `SELECT m.data, m.session_id, COALESCE(s.parent_id, ''), ''
		FROM message m JOIN session s ON s.id = m.session_id
		WHERE m.time_created >= ? AND m.time_created <= ? AND (s.directory = ? OR s.directory = ?)`}
	// 2.x: session_v2·session_message 테이블, 메시지 종류는 type 열(assistant·compaction 등).
	// compaction 요청도 모델 호출이라 토큰이 있으면 센다.
	openCodeSchemaV2 = openCodeSchema{name: "v2", query: `SELECT m.data, m.session_id, COALESCE(s.parent_id, ''), m.type
		FROM session_message m JOIN session_v2 s ON s.id = m.session_id
		WHERE m.type IN ('assistant', 'compaction')
		AND m.time_created >= ? AND m.time_created <= ? AND (s.directory = ? OR s.directory = ?)`}
)

// detectOpenCodeSchema는 테이블 목록으로 형식을 고른다. 2.x로 이전된 DB에 1.x 테이블이
// 남아 있어도 같은 응답을 두 번 세지 않도록 2.x를 우선한다.
func detectOpenCodeSchema(db *sql.DB) (openCodeSchema, error) {
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		return openCodeSchema{}, errors.New("opencode.db를 열지 못함: " + err.Error())
	}
	defer rows.Close()
	tables := map[string]bool{}
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil {
			tables[name] = true
		}
	}
	if err := rows.Err(); err != nil {
		return openCodeSchema{}, errors.New("opencode.db를 열지 못함: " + err.Error())
	}
	switch {
	case tables["session_message"] && tables["session_v2"]:
		return openCodeSchemaV2, nil
	case tables["message"] && tables["session"]:
		return openCodeSchemaV1, nil
	}
	return openCodeSchema{}, errors.New("opencode.db 형식을 인식하지 못함 (지원하지 않는 opencode 버전)")
}

// CollectOpenCode는 opencode.db에서 구간 안에 만들어진 assistant 응답을 합산한다.
// 1.x(message 테이블)와 2.x(session_message 테이블) 형식을 테이블 목록으로 구분한다.
// 세션 directory가 cwd인 것만 센다(서브에이전트 세션도 같은 directory를 가진다).
// DB는 읽기 전용으로 연다 — opencode가 실행 중이어도 쓰기 잠금을 잡지 않는다.
func CollectOpenCode(dbPath, cwd string, windows []Window) (Tokens, error) {
	var t Tokens
	if len(windows) == 0 {
		return t, nil
	}
	if dbPath == "" {
		return t, errors.New("opencode 데이터 경로를 알 수 없음")
	}
	if _, err := os.Stat(dbPath); err != nil {
		return t, errors.New("opencode.db 없음")
	}
	dsn := (&url.URL{Scheme: "file", Path: dbPath, RawQuery: "mode=ro&_pragma=busy_timeout(3000)"}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return t, err
	}
	defer db.Close()

	schema, err := detectOpenCodeSchema(db)
	if err != nil {
		return t, err
	}
	cwds := cwdCandidates(cwd)
	dir2 := cwds[len(cwds)-1]
	subagents := map[string]bool{}
	for _, w := range windows {
		rows, err := db.Query(schema.query, w.Start.UnixMilli(), w.End.UnixMilli(), cwds[0], dir2)
		if err != nil {
			return t, errors.New("opencode.db 형식을 읽지 못함(" + schema.name + "): " + err.Error())
		}
		for rows.Next() {
			var data, sessionID, parentID, kind string
			if rows.Scan(&data, &sessionID, &parentID, &kind) != nil {
				continue
			}
			var m openCodeMessage
			if json.Unmarshal([]byte(data), &m) != nil || m.Tokens == nil {
				continue
			}
			if kind == "" && m.Role != "assistant" { // 1.x: 종류가 data.role에 있다
				continue
			}
			if m.Tokens.Input+m.Tokens.Output+m.Tokens.Reasoning+m.Tokens.Cache.Read+m.Tokens.Cache.Write == 0 {
				continue // 오류로 끝난 응답 등 토큰이 기록되지 않은 메시지
			}
			t.Input += m.Tokens.Input
			t.Output += m.Tokens.Output
			t.Reasoning += m.Tokens.Reasoning
			t.CacheRead += m.Tokens.Cache.Read
			t.CacheWrite += m.Tokens.Cache.Write
			t.CostUSD += m.Cost
			t.Calls++
			t.addModel(m.model())
			if parentID != "" {
				subagents[sessionID] = true
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return t, err
		}
	}
	t.SubagentSessions = len(subagents)
	return t, nil
}
