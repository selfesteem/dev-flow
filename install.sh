#!/usr/bin/env bash
# dev-flow 빌드 & 설치 스크립트
#
# 사용법:
#   ./install.sh              # 빌드 후 /usr/local/bin/dev-flow 로 설치
#   ./install.sh --test       # 설치 전 go vet + go test 실행 (실패 시 중단)
#   PREFIX=$HOME/.local ./install.sh   # $PREFIX/bin 에 설치 (sudo 불필요)
#   ./install.sh --uninstall  # 설치된 바이너리 제거
set -euo pipefail

BIN_NAME="dev-flow"
PREFIX="${PREFIX:-/usr/local}"
INSTALL_DIR="${PREFIX}/bin"
TARGET="${INSTALL_DIR}/${BIN_NAME}"

RUN_TESTS=0
UNINSTALL=0
for arg in "$@"; do
  case "$arg" in
    --test) RUN_TESTS=1 ;;
    --uninstall) UNINSTALL=1 ;;
    -h|--help) sed -n '2,9p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "알 수 없는 옵션: $arg (--help 참고)" >&2; exit 2 ;;
  esac
done

info() { printf '\033[1;36m==>\033[0m %s\n' "$*"; }
fail() { printf '\033[1;31m오류:\033[0m %s\n' "$*" >&2; exit 1; }

# 설치 경로에 쓰기 권한이 없으면 sudo 사용
SUDO=""
check_dir="$INSTALL_DIR"
while [ ! -d "$check_dir" ]; do check_dir="$(dirname "$check_dir")"; done  # 존재하는 가장 가까운 상위
if [ ! -w "$check_dir" ]; then
  command -v sudo >/dev/null 2>&1 || fail "$INSTALL_DIR 쓰기 권한이 없고 sudo도 없습니다. PREFIX를 지정하세요."
  SUDO="sudo"
fi

if [ "$UNINSTALL" -eq 1 ]; then
  if [ -e "$TARGET" ]; then
    info "제거: $TARGET"
    $SUDO rm -f "$TARGET"
  else
    info "설치된 바이너리가 없습니다: $TARGET"
  fi
  exit 0
fi

# 스크립트 위치(= 저장소 루트)에서 빌드
cd "$(dirname "$(readlink -f "$0")")"
[ -f go.mod ] || fail "go.mod를 찾을 수 없습니다. 저장소 루트에서 실행하세요."

# Go 툴체인 탐색 (PATH에 없으면 /usr/local/go/bin 시도)
if ! command -v go >/dev/null 2>&1; then
  if [ -x /usr/local/go/bin/go ]; then
    export PATH="$PATH:/usr/local/go/bin"
  else
    fail "go 명령을 찾을 수 없습니다. Go를 설치하거나 PATH에 추가하세요."
  fi
fi
info "Go: $(go version)"

if [ "$RUN_TESTS" -eq 1 ]; then
  info "go vet ./..."
  go vet ./...
  info "go test ./..."
  go test ./...
fi

# 버전 정보: 커밋 SHA(+dirty)·빌드 시각·소스 경로 — ldflags로 바이너리에 주입
VERSION="$(git describe --always --dirty 2>/dev/null || echo unknown)"
COMMIT="$(git rev-parse HEAD 2>/dev/null || echo dev)"
if [ -n "$(git status --porcelain 2>/dev/null)" ]; then
  COMMIT="${COMMIT}-dirty"
fi
BUILD_DATE="$(date -u '+%Y-%m-%dT%H:%M:%SZ')"
SOURCE_DIR="$(pwd)"
VERSION_PKG="github.com/selfesteem/dev-flow/internal/version"
LDFLAGS="-X ${VERSION_PKG}.Commit=${COMMIT} -X ${VERSION_PKG}.BuildDate=${BUILD_DATE} -X ${VERSION_PKG}.SourceDir=${SOURCE_DIR}"

BUILD_DIR="$(mktemp -d)"
trap 'rm -rf "$BUILD_DIR"' EXIT

info "빌드 중 (${VERSION})..."
go build -trimpath -ldflags "${LDFLAGS}" -o "${BUILD_DIR}/${BIN_NAME}" .

info "설치: ${TARGET}"
$SUDO mkdir -p "$INSTALL_DIR"
$SUDO install -m 0755 "${BUILD_DIR}/${BIN_NAME}" "$TARGET"

# 검증: 설치 파일과 PATH 상 실제 실행될 바이너리 확인
[ -x "$TARGET" ] || fail "설치 확인 실패: $TARGET"
RESOLVED="$(command -v "$BIN_NAME" || true)"
if [ "$RESOLVED" != "$TARGET" ]; then
  printf '\033[1;33m주의:\033[0m PATH에서 %s 대신 %s 가 먼저 실행됩니다.\n' "$TARGET" "${RESOLVED:-(없음)}"
fi
info "완료: ${TARGET} (${VERSION})"
