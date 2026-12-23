#!/usr/bin/env bash
# prepublish-check.sh — 공개 저장소 전환 전 민감 정보 점검
#
# 사용법:
#   scripts/prepublish-check.sh                        # 작업 트리(추적 파일) 점검, 문제 시 exit 1
#   scripts/prepublish-check.sh --history              # 위 점검 + git 이력 경고(경고는 exit 코드에 영향 없음)
#   scripts/prepublish-check.sh --history --strict     # 이력의 금지 항목을 FAIL로 처리(exit 1)
#   scripts/prepublish-check.sh --strict-history       # 위와 같음(단일 옵션 형태)
#   scripts/prepublish-check.sh --check-email <email>  # 이메일 1건의 금지 도메인 판정(저장소 불필요)
#
# 점검 항목:
#   1. 추적 파일(git ls-files) 내용의 비공개 키워드
#      - 기본: 로컬 홈 경로(/home/), file:/// URL, 토큰 패턴(ghp_·gho_·github_pat_·sk-·AKIA·PRIVATE KEY)
#      - 추가: PREPUBLISH_DENY 환경변수(쉼표 구분) 또는 .prepublish-deny 파일(줄별, '#' 주석 가능)
#        내용 키워드(회사명·고객사명 등)는 이곳에 넣는다. 값은 grep -E 정규식으로 해석된다.
#   2. 추적 금지 파일: *.log, opencode.json, .dev-flow/plans/, knowledge.db*, .env*
#   3. --history: 이력의 작성자·커미터 이메일과 이력에만 남은 경로의 키워드 일치를 경고로만 출력.
#      --strict(또는 --strict-history)가 붙는 엄격 모드에서는 다음 항목이 경고 대신 FAIL(exit 1):
#      - 작성자·커미터 이메일의 도메인이 금지 목록(.prepublish-deny-emails 또는 PREPUBLISH_DENY_EMAILS)에 맞는 경우
#      - 이력에만 남은 경로가 DENY 키워드 또는 엄격 전용 이력 패턴에 맞는 경우
#      그 밖의 이메일은 지금처럼 WARN만 낸다.
#   4. --check-email: 인자 이메일이 금지 도메인이면 exit 1, 아니면 exit 0(저장소 없이 동작).
#      prepare-public-squash.sh가 작성자 이메일 사전 검증에 사용한다.
#
# 이메일·이력 환경변수:
#   PREPUBLISH_DENY_EMAILS   금지 도메인/주소 목록(쉼표 구분) — .prepublish-deny-emails 파일보다 우선한다.
#                            '@'가 없으면 도메인(서브도메인 포함) 매칭, '@'가 있으면 주소 완전 일치.
#   PREPUBLISH_ALLOW_EMAILS  허용 주소 목록(쉼표 구분, 완전 일치) — 이 경고를 아예 내지 않는다.
#   PREPUBLISH_HISTORY_REFS  이력 점검 ref(기본 --all). 예: HEAD — 분리 worktree 단일 브랜치 점검용.
#
# 종료 코드: 문제 없음 0, 발견 1, 사용법 오류 2

set -u

usage() {
    sed -n '2,31p' "$0" >&2
    exit 2
}

HISTORY=0
STRICT=0
CHECK_EMAIL=""
while [ $# -gt 0 ]; do
    case "$1" in
        --history) HISTORY=1 ;;
        --strict) STRICT=1 ;;
        --strict-history) STRICT=1; HISTORY=1 ;;
        --check-email)
            [ $# -lt 2 ] && usage
            CHECK_EMAIL="$2"; shift ;;
        -h|--help) usage ;;
        *) echo "알 수 없는 인자: $1" >&2; usage ;;
    esac
    shift
done
# --strict는 이력 게이트라 단독으로 써도 --history를 포함한 것으로 본다.
[ "$STRICT" = 1 ] && HISTORY=1

# --- 이메일 판정 목록(공개 저장소에는 실값을 두지 않는다) ---
# 우선순위: PREPUBLISH_DENY_EMAILS 환경변수 → 저장소 루트의 .prepublish-deny-emails 파일(비추적, 줄별, '#' 주석).
DENY_EMAIL_DOMAINS=()
_deny_emails_file="$(git rev-parse --show-toplevel 2>/dev/null)/.prepublish-deny-emails"
if [ -z "${PREPUBLISH_DENY_EMAILS:-}" ] && [ -f "$_deny_emails_file" ]; then
    while IFS= read -r line || [ -n "$line" ]; do
        line="${line%%#*}"
        line="${line#"${line%%[![:space:]]*}"}"; line="${line%"${line##*[![:space:]]}"}"
        [ -n "$line" ] && DENY_EMAIL_DOMAINS+=("$line")
    done <"$_deny_emails_file"
fi
if [ -n "${PREPUBLISH_DENY_EMAILS:-}" ]; then
    DENY_EMAIL_DOMAINS=()
    IFS=',' read -r -a _override <<<"$PREPUBLISH_DENY_EMAILS"
    for d in "${_override[@]}"; do
        d="${d#"${d%%[![:space:]]*}"}"; d="${d%"${d##*[![:space:]]}"}"
        [ -n "$d" ] && DENY_EMAIL_DOMAINS+=("$d")
    done
fi
ALLOW_EMAILS=()
if [ -n "${PREPUBLISH_ALLOW_EMAILS:-}" ]; then
    IFS=',' read -r -a _allow <<<"$PREPUBLISH_ALLOW_EMAILS"
    for a in "${_allow[@]}"; do
        a="${a#"${a%%[![:space:]]*}"}"; a="${a%"${a##*[![:space:]]}"}"
        [ -n "$a" ] && ALLOW_EMAILS+=("$a")
    done
fi
# 이력 점검 대상 ref(기본 --all). 분리 worktree에서 단일 브랜치만 점검할 때 HEAD로 지정.
HISTORY_REFS="${PREPUBLISH_HISTORY_REFS:---all}"

email_is_denied() {  # $1=이메일 → 금지 도메인/주소와 일치하면 0
    [ ${#DENY_EMAIL_DOMAINS[@]} -eq 0 ] && return 1
    local e="${1,,}" d domain
    domain="${e##*@}"
    for d in "${DENY_EMAIL_DOMAINS[@]}"; do
        d="${d,,}"
        case "$d" in
            *@*) [ "$e" = "$d" ] && return 0 ;;
            *)   [ "$domain" = "$d" ] && return 0
                 case "$domain" in *."$d") return 0 ;; esac ;;
        esac
    done
    return 1
}

email_is_allowed() {  # $1=이메일 → 허용 목록 완전 일치면 0
    [ ${#ALLOW_EMAILS[@]} -eq 0 ] && return 1
    local e="${1,,}" a
    for a in "${ALLOW_EMAILS[@]}"; do
        [ "$e" = "${a,,}" ] && return 0
    done
    return 1
}

# --- --check-email: 이메일 단독 판정(저장소 없이 사용) ---
if [ -n "$CHECK_EMAIL" ]; then
    if email_is_allowed "$CHECK_EMAIL"; then
        echo "허용 목록 이메일: $CHECK_EMAIL"
        exit 0
    fi
    if email_is_denied "$CHECK_EMAIL"; then
        echo "금지 도메인 이메일: $CHECK_EMAIL" >&2
        exit 1
    fi
    echo "금지 도메인 아님: $CHECK_EMAIL"
    exit 0
fi

# 저장소 루트에서 실행(추적 파일 경로를 상대경로로 보고하기 위해).
ROOT=$(git rev-parse --show-toplevel 2>/dev/null) || {
    echo "git 저장소가 아닙니다." >&2
    exit 2
}
cd "$ROOT"

# 이 스크립트 자신은 deny 패턴을 정의·설명해야 하므로 검사 대상에서 제외한다.
SELF_REL=$(realpath --relative-to="$ROOT" "$0" 2>/dev/null || printf '%s' "$0")

# 기본 deny 패턴(정규식). 회사명·사용자명은 여기에 넣지 않는다.
DEFAULT_DENY=(
    '/home/'
    'file:///'
    'ghp_[A-Za-z0-9]{16,}'
    'gho_[A-Za-z0-9]{16,}'
    'github_pat_[A-Za-z0-9_]{20,}'
    'sk-[A-Za-z0-9]{20,}'
    'AKIA[0-9A-Z]{16}'
    'BEGIN (RSA |EC |OPENSSH |DSA )?PRIVATE KEY'
)

# 사용자 정의 패턴 수집: PREPUBLISH_DENY(쉼표) → .prepublish-deny(줄별).
DENY=("${DEFAULT_DENY[@]}")
if [ -n "${PREPUBLISH_DENY:-}" ]; then
    IFS=',' read -r -a extra <<<"$PREPUBLISH_DENY"
    for p in "${extra[@]}"; do
        p="${p#"${p%%[![:space:]]*}"}"; p="${p%"${p##*[![:space:]]}"}"
        [ -n "$p" ] && DENY+=("$p")
    done
fi
if [ -f .prepublish-deny ]; then
    while IFS= read -r line || [ -n "$line" ]; do
        line="${line%%#*}"
        line="${line#"${line%%[![:space:]]*}"}"; line="${line%"${line##*[![:space:]]}"}"
        [ -n "$line" ] && DENY+=("$line")
    done <.prepublish-deny
fi

# 추적 금지 파일 패턴(경로 전체에 정규식 매칭).
FORBIDDEN=(
    '\.log$'
    '(^|/)opencode\.json$'
    '^\.dev-flow/plans/'
    'knowledge\.db'
    '\.env'
)

# 엄격 모드에서만 적용하는 이력 경로 패턴(내용 점검에는 쓰지 않는다 —
# 이 문자열을 담은 이 스크립트 자신은 SELF_REL 제외로 본 점검에 걸리지 않는다).
# 고객사명 등 실값은 .prepublish-deny(비추적)에 넣는다 — DENY 키워드는 엄격 이력 판정에도 쓰인다.
HISTORY_STRICT_DENY=(
    'AI_PLAN_.*SEO'
)

fail=0
warn() { echo "[WARN] $*" >&2; }
failout() { echo "[FAIL] $*" >&2; fail=1; }

tracked=$(git ls-files | grep -vxF "$SELF_REL" || true)

# --- 점검 1: 추적 파일 내용의 deny 키워드 ---
if [ -n "$tracked" ]; then
    grep_args=()
    for p in "${DENY[@]}"; do
        grep_args+=(-e "$p")
    done
    # -I: 바이너리 스킵, -n: 줄 번호, -E: 정규식
    while IFS= read -r match; do
        [ -n "$match" ] && failout "내용 키워드: $match"
    done < <(printf '%s\n' "$tracked" | xargs grep -nIE "${grep_args[@]}" 2>/dev/null || true)
fi

# --- 점검 2: 추적 금지 파일 ---
while IFS= read -r f; do
    [ -z "$f" ] && continue
    for p in "${FORBIDDEN[@]}"; do
        if printf '%s' "$f" | grep -qE "$p"; then
            failout "추적 금지 파일: $f"
            break
        fi
    done
done <<<"$tracked"

# --- 점검 3(--history): 이력 경고 — 엄격 모드(--strict)에서는 금지 항목이 FAIL ---
if [ "$HISTORY" = 1 ]; then
    emails=$( { git log $HISTORY_REFS --format='%ae' 2>/dev/null; git log $HISTORY_REFS --format='%ce' 2>/dev/null; } | sort -u )
    for e in $emails; do
        [ -z "$e" ] && continue
        email_is_allowed "$e" && continue
        if email_is_denied "$e"; then
            if [ "$STRICT" = 1 ]; then
                failout "금지 도메인 이메일(이력): $e"
            else
                warn "이력 이메일: $e"
            fi
        else
            warn "이력 이메일: $e"
        fi
    done

    # 이력에만 남은 경로(현재 트리에 없는 파일) 중 deny 키워드 일치.
    # comm은 입력이 정렬되어 있어야 하므로 양쪽 다 C 로케일 기준으로 정렬한다.
    historical=$(git log $HISTORY_REFS --name-only --pretty=format: 2>/dev/null | LC_ALL=C sort -u)
    if [ -n "$historical" ]; then
        gone=$(comm -23 <(printf '%s\n' "$historical") <(printf '%s\n' "$tracked" | LC_ALL=C sort))
        for f in $gone; do
            [ -z "$f" ] && continue
            matched=""
            for p in "${DENY[@]}"; do
                if printf '%s' "$f" | grep -qE "$p"; then
                    matched=1
                    break
                fi
            done
            if [ -n "$matched" ]; then
                if [ "$STRICT" = 1 ]; then
                    failout "이력에만 남은 경로: $f"
                else
                    warn "이력에만 남은 경로: $f"
                fi
                continue
            fi
            # 엄격 전용 패턴은 --strict에서만 판정한다(일반 --history 출력은 기존과 같게 유지).
            if [ "$STRICT" = 1 ]; then
                for p in "${HISTORY_STRICT_DENY[@]}"; do
                    if printf '%s' "$f" | grep -qE "$p"; then
                        failout "이력에만 남은 경로(엄격 패턴): $f"
                        break
                    fi
                done
            fi
        done
    fi
fi

if [ "$fail" = 1 ]; then
    echo "공개 전 점검 실패 — 위 항목을 제거하거나 추적에서 해제하세요." >&2
    exit 1
fi
if [ "$HISTORY" = 1 ] && [ "$STRICT" = 1 ]; then
    echo "공개 전 점검 통과(엄격 이력 판정 포함)"
elif [ "$HISTORY" = 1 ]; then
    echo "공개 전 점검 통과(이력 경고는 위 WARN 참조)"
else
    echo "공개 전 점검 통과"
fi
exit 0
