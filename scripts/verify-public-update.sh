#!/usr/bin/env bash
# verify-public-update.sh — 공개 저장소의 익명(무자격) 접근·update 동작 확인
#
# 사용법:
#   scripts/verify-public-update.sh <owner>/<repo> [--bin <dev-flow-실행파일>]
#
# 확인 항목(자격 증명을 모두 차단한 격리 환경에서 실행):
#   1. git ls-remote 로 https://github.com/<owner>/<repo>.git 의 main 브랜치 SHA를 읽는다.
#   2. 격리 환경에서 dev-flow update --check 를 실행한다 — 종료 코드가 0(최신/알 수 없음) 또는
#      10(업데이트 있음)이면 통과, 1(오류)이면 실패.
#
# 차단 방법: GITHUB_TOKEN·GH_TOKEN 제거, GIT_CONFIG_GLOBAL=/dev/null(자격증명 헬퍼 차단),
#   GIT_CONFIG_NOSYSTEM=1, GIT_TERMINAL_PROMPT=0, HOME·XDG_CONFIG_HOME·XDG_CACHE_HOME 임시
#   격리(~/.netrc 등 차단), PATH 앞에 항상 실패하는 gh 스텁 배치(gh auth token 차단).
#   통과하면 토큰 없는 클라이언트도 이 저장소를 읽고 업데이트를 확인할 수 있다.
#
# dev-flow 실행 파일 해석 순서: --bin 인자 > DEV_FLOW_BIN 환경변수 > 저장소 루트의
#   ./dev-flow > go build 로 임시 빌드(go 가 없으면 exit 2).
#   대상 저장소는 임시 로컬 설정(.dev-flow/config.json)으로 강제하므로 사용자 설정과 무관하다.
#
# 종료 코드: 성공 0, 확인 실패 1, 사용법·준비 오류 2

set -u
set -o pipefail

usage() {
    sed -n '2,21p' "$0" >&2
    exit 2
}

REPO=""
BIN_ARG=""
while [ $# -gt 0 ]; do
    case "$1" in
        --bin) [ $# -lt 2 ] && usage; BIN_ARG="$2"; shift ;;
        -h|--help) usage ;;
        -*) echo "알 수 없는 인자: $1" >&2; usage ;;
        *)  if [ -z "$REPO" ]; then REPO="$1"; else echo "인자가 많습니다: $1" >&2; usage; fi ;;
    esac
    shift
done

[ -z "$REPO" ] && { echo "<owner>/<repo>를 지정하세요." >&2; usage; }
if ! printf '%s' "$REPO" | grep -qE '^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$'; then
    echo "저장소는 <owner>/<repo> 형식이어야 합니다: $REPO" >&2
    exit 2
fi

CALLER_PWD=$(pwd)
ROOT=$(git rev-parse --show-toplevel 2>/dev/null) || {
    echo "git 저장소가 아닙니다(스크립트 루트 탐색에 필요)." >&2
    exit 2
}
cd "$ROOT"

# to_abs: $1=기준 디렉터리, $2=경로 → 절대 경로.
to_abs() {
    case "$2" in
        /*) printf '%s' "$2" ;;
        *)  printf '%s/%s' "$1" "$2" ;;
    esac
}

# --- dev-flow 실행 파일 해석 ---
BIN=""
if [ -n "$BIN_ARG" ]; then
    BIN=$(to_abs "$CALLER_PWD" "$BIN_ARG")
    [ -x "$BIN" ] || { echo "실행 파일이 없거나 실행 불가: $BIN" >&2; exit 2; }
fi
if [ -z "$BIN" ] && [ -n "${DEV_FLOW_BIN:-}" ]; then
    BIN=$(to_abs "$ROOT" "$DEV_FLOW_BIN")
    [ -x "$BIN" ] || { echo "DEV_FLOW_BIN 실행 불가: $BIN" >&2; exit 2; }
fi
if [ -z "$BIN" ] && [ -x "$ROOT/dev-flow" ]; then
    BIN="$ROOT/dev-flow"
fi

WORK=$(mktemp -d "${TMPDIR:-/tmp}/dev-flow-verify.XXXXXX") || exit 2
trap 'rm -rf "$WORK"' EXIT

if [ -z "$BIN" ]; then
    # go 가 PATH 에 없으면 일반적인 설치 위치를 시도한다.
    if ! command -v go >/dev/null 2>&1 && [ -x /usr/local/go/bin/go ]; then
        PATH="/usr/local/go/bin:$PATH"
    fi
    if ! command -v go >/dev/null 2>&1; then
        echo "dev-flow 실행 파일을 찾을 수 없습니다 — ./dev-flow 를 빌드하거나 --bin 으로 지정하세요." >&2
        exit 2
    fi
    if ! go build -o "$WORK/dev-flow" .; then
        echo "go build 실패 — dev-flow 바이너리를 --bin 으로 지정하세요." >&2
        exit 2
    fi
    BIN="$WORK/dev-flow"
fi

# --- 격리 환경(자격 증명 없는 클라이언트 시뮬레이션) ---
ISO="$WORK/iso"
mkdir -p "$ISO/home" "$ISO/xdg" "$ISO/cache" "$ISO/bin" "$ISO/cwd/.dev-flow" || exit 2
# gh auth token 이 절대 성공하지 않게 하는 스텁(진짜 gh 를 가린다).
printf '#!/usr/bin/env bash\necho "gh: isolated stub (no auth)" >&2\nexit 1\n' >"$ISO/bin/gh"
chmod +x "$ISO/bin/gh"
# 대상 저장소를 강제하는 임시 로컬 설정(전역 설정은 XDG 격리로 무시된다).
printf '{"update": {"repo": "%s", "branch": "main", "channel": "commit", "timeoutMs": 30000}}\n' \
    "$REPO" >"$ISO/cwd/.dev-flow/config.json"

ORIG_PATH="$PATH"

# run_anon: 토큰·자격증명 헬퍼·프롬프트를 차단한 환경에서 명령을 실행한다.
run_anon() {
    env -u GITHUB_TOKEN -u GH_TOKEN -u GIT_ASKPASS \
        HOME="$ISO/home" XDG_CONFIG_HOME="$ISO/xdg" XDG_CACHE_HOME="$ISO/cache" \
        GIT_TERMINAL_PROMPT=0 GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 \
        PATH="$ISO/bin:$ORIG_PATH" \
        "$@"
}

URL="https://github.com/$REPO.git"

echo "== 1/2: 무인증 git ls-remote =="
sha=$(run_anon git ls-remote "$URL" refs/heads/main 2>"$WORK/ls.err" | awk '{print $1}')
if [ -z "$sha" ]; then
    echo "[FAIL] $URL 의 main 브랜치를 익명으로 조회하지 못했습니다 — 저장소가 공개 상태인지 확인하세요." >&2
    sed -n '1,4p' "$WORK/ls.err" >&2
    exit 1
fi
echo "[OK] 익명 ls-remote 성공: main = ${sha:0:12}"

echo "== 2/2: 격리 환경 dev-flow update --check =="
( cd "$ISO/cwd" && run_anon "$BIN" update --check ) >"$WORK/update.out" 2>&1
code=$?
cat "$WORK/update.out"
case "$code" in
    0)  echo "[OK] 익명 update 확인 동작(exit 0 — 최신 또는 로컬 버전 알 수 없음)" ;;
    10) echo "[OK] 익명 update 확인 동작(exit 10 — 업데이트 안내 정상 동작)" ;;
    *)  echo "[FAIL] dev-flow update --check 종료 코드 $code (기대 0 또는 10)" >&2
        exit 1 ;;
esac

echo "무자격 확인 통과: 토큰 없는 클라이언트도 $REPO 를 읽고 업데이트를 확인할 수 있습니다."
exit 0
