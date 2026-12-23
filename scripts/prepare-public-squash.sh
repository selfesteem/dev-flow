#!/usr/bin/env bash
# prepare-public-squash.sh — 공개용 squash 단일 커밋 준비(원격 조작 없음)
#
# 사용법:
#   scripts/prepare-public-squash.sh --out <새-디렉터리> --author-name <이름> --author-email <이메일> [--message <msg>]
#   scripts/prepare-public-squash.sh --orphan <브랜치명> --author-name <이름> --author-email <이메일> [--message <msg>]
#
# 동작:
#   현재 HEAD의 추적 파일만으로 부모 없는 단일 커밋(이력 없는 squash)을 만든다.
#     --out     git archive HEAD를 비어 있는 새 디렉터리에 풀고 git init 후 커밋한다(권장).
#     --orphan  임시 git worktree에서 orphan 브랜치를 만들어 커밋한다. 현재 작업 트리·브랜치는 그대로.
#   작성자·커미터 이름/이메일은 인자 값을 그대로 사용한다(GitHub noreply 주소 권장).
#   시작 조건(위반 시 중단): 추적 파일에 미커밋 변경이 있으면 안 됨(비추적 신규 파일은 허용 —
#   squash에 포함되지 않으므로), prepublish-check.sh 기본 점검 통과, --author-email이 금지 도메인이면 거부.
#   커밋 후 결과 저장소에서 prepublish-check.sh --history --strict를 실행해 실패하면 exit 1로 끝낸다.
#   원격 추가·push·가시성 변경은 절대 실행하지 않고 게시 명령은 안내문으로만 출력한다.
#
# 종료 코드: 0=성공, 1=게시 점검 실패, 2=사용법·사전 조건 오류

set -u
set -o pipefail

usage() {
    sed -n '2,18p' "$0" >&2
    exit 2
}

MODE=""
BRANCH=""
OUT=""
AUTHOR_NAME=""
AUTHOR_EMAIL=""
MESSAGE="Initial public release"

while [ $# -gt 0 ]; do
    case "$1" in
        --out)          [ $# -lt 2 ] && usage; MODE=out; OUT="$2"; shift ;;
        --orphan)       [ $# -lt 2 ] && usage; MODE=orphan; BRANCH="$2"; shift ;;
        --author-name)  [ $# -lt 2 ] && usage; AUTHOR_NAME="$2"; shift ;;
        --author-email) [ $# -lt 2 ] && usage; AUTHOR_EMAIL="$2"; shift ;;
        --message)      [ $# -lt 2 ] && usage; MESSAGE="$2"; shift ;;
        -h|--help) usage ;;
        *) echo "알 수 없는 인자: $1" >&2; usage ;;
    esac
    shift
done

[ -z "$MODE" ] && { echo "--out 또는 --orphan 중 하나를 지정하세요." >&2; usage; }
[ -n "$OUT" ] && [ -n "$BRANCH" ] && { echo "--out과 --orphan은 함께 쓸 수 없습니다." >&2; usage; }
[ -z "$AUTHOR_NAME" ] && { echo "--author-name이 필요합니다." >&2; usage; }
[ -z "$AUTHOR_EMAIL" ] && { echo "--author-email이 필요합니다." >&2; usage; }

ROOT=$(git rev-parse --show-toplevel 2>/dev/null) || {
    echo "git 저장소가 아닙니다." >&2
    exit 2
}
cd "$ROOT"

# --- 사전 조건 1: 작성자 이메일이 금지 도메인이면 거부(exit 2) ---
email_verdict=$(bash scripts/prepublish-check.sh --check-email "$AUTHOR_EMAIL" 2>&1) || {
    echo "$email_verdict" >&2
    echo "금지 도메인 이메일로는 squash 커밋을 만들 수 없습니다." >&2
    exit 2
}

# --- 사전 조건 2: 추적 파일에 미커밋 변경이 있으면 중단 ---
# 비추적(gitignore·신규) 파일은 squash 대상이 아니므로 허용한다.
if git status --porcelain | grep -qv '^??'; then
    echo "작업 트리에 미커밋 변경이 있습니다(추적 파일 기준). 먼저 커밋하거나 정리하세요." >&2
    exit 2
fi

# --- 사전 조건 3: 기본 게시 점검 통과 ---
if ! bash scripts/prepublish-check.sh; then
    echo "prepublish-check.sh 기본 점검 실패 — squash를 만들지 않습니다." >&2
    exit 1
fi

ORIG_SHA=$(git rev-parse HEAD) || {
    echo "HEAD를 읽을 수 없습니다(빈 저장소?)." >&2
    exit 2
}

# verify_result: 결과 저장소의 무결성과 엄격 게이트를 검증한다.
#   $1 = 결과 디렉터리, $2 = PREPUBLISH_HISTORY_REFS 값(빈 값이면 기본 --all)
# 실패 원인을 stderr에 출력하고 0/1을 돌려준다.
verify_result() {
    local dir="$1" refs="${2:-}"
    local count ae ce
    count=$(git -C "$dir" rev-list --count HEAD)
    if [ "$count" != 1 ]; then
        echo "결과 커밋 수가 1이 아닙니다: $count" >&2
        return 1
    fi
    ae=$(git -C "$dir" log -1 --format='%ae')
    ce=$(git -C "$dir" log -1 --format='%ce')
    if [ "$ae" != "$AUTHOR_EMAIL" ] || [ "$ce" != "$AUTHOR_EMAIL" ]; then
        echo "작성자/커미터 이메일이 인자와 다릅니다: author=$ae committer=$ce" >&2
        return 1
    fi
    if ! diff <(git -C "$dir" ls-files | LC_ALL=C sort) \
              <(git ls-tree -r --name-only "$ORIG_SHA" | LC_ALL=C sort) >/dev/null; then
        echo "추적 파일 목록이 원본 HEAD와 다릅니다." >&2
        return 1
    fi
    if [ -n "$refs" ]; then
        if ! (cd "$dir" && PREPUBLISH_HISTORY_REFS="$refs" bash scripts/prepublish-check.sh --history --strict); then
            echo "엄격 이력 점검 실패(--history --strict) — 게시 조건을 충족하지 못했습니다." >&2
            return 1
        fi
    else
        if ! (cd "$dir" && bash scripts/prepublish-check.sh --history --strict); then
            echo "엄격 이력 점검 실패(--history --strict) — 게시 조건을 충족하지 못했습니다." >&2
            return 1
        fi
    fi
    return 0
}

# print_guidance: 사용자가 직접 실행할 게시 명령 안내(이 스크립트는 실행하지 않는다).
print_guidance() {
    cat <<'EOF'

다음 게시 명령은 사용자가 직접 실행하세요(이 스크립트는 실행하지 않습니다).
외부 공개 작업은 되돌리기 어렵습니다.

  1) 기존 비공개 저장소 이름 변경 후 보관:
       gh repo rename <new-name> -R <기존-owner>/<기존-repo>
       gh repo archive <기존-owner>/<new-name>
  2) 새 공개 저장소 생성:
       gh repo create <owner>/<repo> --public
  3) squash 결과 push:
       (cd <결과-디렉터리> && git remote add origin https://github.com/<owner>/<repo>.git && git push -u origin main)
     orphan 브랜치 방식이라면 원본 저장소에서:
       git push https://github.com/<owner>/<repo>.git <브랜치>:main
  4) 게시 후 무자격 update 동작 확인:
       scripts/verify-public-update.sh <owner>/<repo>
EOF
}

if [ "$MODE" = orphan ]; then
    # ---------- orphan 브랜치 모드: 현재 작업 트리·브랜치는 건드리지 않는다 ----------
    if git show-ref --verify --quiet "refs/heads/$BRANCH"; then
        echo "이미 존재하는 브랜치입니다: $BRANCH" >&2
        exit 2
    fi

    TMP_BASE=$(mktemp -d "${TMPDIR:-/tmp}/dev-flow-squash.XXXXXX") || {
        echo "임시 디렉터리 생성 실패" >&2
        exit 2
    }
    WT="$TMP_BASE/wt"

    cleanup_orphan() {  # $1=1이면 브랜치 유지, 아니면 삭제
        git worktree remove --force "$WT" >/dev/null 2>&1 || true
        rm -rf "$TMP_BASE"
        if [ "${1:-0}" != 1 ]; then
            git branch -D "$BRANCH" >/dev/null 2>&1 || true
        fi
    }

    if ! git worktree add --detach "$WT" "$ORIG_SHA" >/dev/null; then
        echo "임시 worktree 생성 실패" >&2
        cleanup_orphan 0
        exit 2
    fi
    if ! git -C "$WT" switch --orphan "$BRANCH" >/dev/null 2>&1; then
        echo "orphan 브랜치 전환 실패: $BRANCH" >&2
        cleanup_orphan 0
        exit 2
    fi
    # 전환 시 지워진 worktree 파일을 HEAD 트리로 되살린다(트리 내용 == 원본 HEAD).
    if ! git -C "$WT" checkout "$ORIG_SHA" -- . 2>/dev/null; then
        echo "HEAD 트리 복원 실패" >&2
        cleanup_orphan 0
        exit 2
    fi
    if ! GIT_AUTHOR_NAME="$AUTHOR_NAME" GIT_AUTHOR_EMAIL="$AUTHOR_EMAIL" \
         GIT_COMMITTER_NAME="$AUTHOR_NAME" GIT_COMMITTER_EMAIL="$AUTHOR_EMAIL" \
         git -C "$WT" commit -q -m "$MESSAGE"; then
        echo "squash 커밋 생성 실패" >&2
        cleanup_orphan 0
        exit 1
    fi

    # 결과 검증. worktree는 원본 이력 ref를 공유하므로 이력 점검은 HEAD(=orphan 브랜치)로 한정한다.
    if ! verify_result "$WT" HEAD; then
        cleanup_orphan 0
        exit 1
    fi

    BRANCH_SHA=$(git rev-parse --short "$BRANCH")
    cleanup_orphan 1
    echo "orphan 브랜치 준비 완료: $BRANCH (커밋 $BRANCH_SHA, 부모 없는 단일 커밋)"
    echo "임시 worktree는 제거했고 브랜치만 남겼습니다. 현재 작업 트리·브랜치는 변경하지 않았습니다."
    print_guidance
    exit 0
fi

# ---------- --out 모드: 비어 있는 새 디렉터리에 결과 저장소를 만든다 ----------
if [ -e "$OUT" ]; then
    if [ -n "$(ls -A "$OUT")" ]; then
        echo "출력 디렉터리가 비어 있지 않습니다: $OUT" >&2
        exit 2
    fi
else
    if ! mkdir -p "$OUT"; then
        echo "출력 디렉터리 생성 실패: $OUT" >&2
        exit 2
    fi
fi

if ! git archive --format=tar "$ORIG_SHA" | tar -x -C "$OUT"; then
    echo "git archive 추출 실패: $OUT" >&2
    exit 1
fi
if ! git -C "$OUT" init -q; then
    echo "git init 실패: $OUT" >&2
    exit 1
fi
if ! git -C "$OUT" symbolic-ref HEAD refs/heads/main; then
    echo "기본 브랜치(main) 설정 실패" >&2
    exit 1
fi
if ! git -C "$OUT" add -A; then
    echo "git add 실패: $OUT" >&2
    exit 1
fi
if ! GIT_AUTHOR_NAME="$AUTHOR_NAME" GIT_AUTHOR_EMAIL="$AUTHOR_EMAIL" \
     GIT_COMMITTER_NAME="$AUTHOR_NAME" GIT_COMMITTER_EMAIL="$AUTHOR_EMAIL" \
     git -C "$OUT" commit -q -m "$MESSAGE"; then
    echo "squash 커밋 생성 실패" >&2
    exit 1
fi

if ! verify_result "$OUT" ""; then
    echo "결과 디렉터리는 원인 확인을 위해 유지합니다: $OUT" >&2
    exit 1
fi

echo "공개용 squash 저장소 준비 완료: $OUT (커밋 $(git -C "$OUT" rev-parse --short HEAD), 브랜치 main, 부모 없는 단일 커밋)"
print_guidance
exit 0
