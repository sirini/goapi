# ⚡ GOAPI for NUBO v2

<p align="center">
  <img src="https://img.shields.io/badge/Version-v2.0.3-C86442?style=flat-square" alt="version">
  <img src="https://img.shields.io/badge/Go-1.26%2B-00ADD8?style=flat-square" alt="go">
  <img src="https://img.shields.io/badge/HTTP-Fiber%20v3%20%2B%20goccy%2Fgo--json-2ECC71?style=flat-square" alt="fiber">
  <img src="https://img.shields.io/github/license/sirini/goapi?style=flat-square&color=5D6D7E" alt="license">
</p>

**GOAPI**는 오픈소스 한국형 커뮤니티 빌더 **[NUBO v2](https://github.com/sirini/nubo)**의 공식 Go 백엔드 엔진입니다.

> **일반 NUBO 운영자라면 이 저장소를 clone하거나 수정할 필요가 없습니다.**
> [NUBO 저장소](https://github.com/sirini/nubo)에서 `./bin/nubo download`를 실행하면 검증된 공식 `goapi` 바이너리와 `libvips` 런타임이 자동으로 준비됩니다. 사이트별 디자인·화면 개조는 NUBO의 `app/skins/`에서만 작업하시는 것을 권장합니다.

---

## 왜 Go 기반 백엔드인가요? (v2 성능 설계)

PHP 기반 커뮤니티(그누보드·라이믹스 등)의 요청당 프로세스 부트스트랩과 이미지 처리 병목을 근본적으로 해결하기 위해 Go 네이티브 엔진으로 설계했습니다.

- **초고속 HTTP & JSON**: `GoFiber v3` + `goccy/go-json` (표준 `encoding/json` 대비 2~4배 빠른 직렬화, 구형 x86-64 SSE2 가상서버에서도 안전 동작) + Brotli/Gzip 응답 압축
- **SQL N+1 제거 & 병렬 고루틴 조회**:
  - 홈 피드: 20개 게시글 기준 **141회 개별 SQL → 6회 병렬 배치(`IN`) 쿼리**로 축소
  - 사진 갤러리/게시글 첨부 이미지: **3N+1 쿼리 → 단일 `LEFT JOIN` 1회** (썸네일·EXIF·AI 설명 통합 조회)
  - 게시글 상세·목록: 독립 읽기 쿼리를 `sync.WaitGroup` 고루틴으로 병렬 처리
- **MySQL 단일 왕복**: `interpolateParams=true`로 파라미터 쿼리당 왕복 횟수를 3회(`PREPARE/EXEC/CLOSE`)에서 **1회**로 단축 + 커넥션 풀 유휴 관리
- **C 네이티브 `libvips` 이미지 엔진**: 대용량 사진 업로드·WebP 썸네일·EXIF 추출을 저메모리로 초고속 처리
- **인메모리 정책 캐시 & 무중단 종료**: `site_setting` RWMutex 캐시(저장 시 즉시 무효화), `SIGTERM`/`SIGINT` 10초 Graceful Shutdown

---

## 주요 담당 기능

- **인증 · 회원 · 보안**: JWT 액세스/리프레시 토큰, Apple·Google·Naver·Kakao 소셜 로그인, 이메일 인증/초대 전용 가입, 보안 감사 로그(KST 기준·CSV 내보내기)
- **커뮤니티 코어**: 게시판·블로그·사진 갤러리·중고거래, 다층 댓글 스레드, 20종 리액션, 1:1 대화, `@멘션` 알림, 댓글 `도움됐어요` 감사 보상
- **성장 & 보상 엔진**: 일반 회원 자동 등업(Lv.1~8, Lv.9 관리자 격리), 영구 업적 배지 8종 + 관리자 커스텀 배지, 포인트 적립/소모 내역 API
- **AI 글쓰기 어시스턴트 & 예산 통제**:
  - OpenAI(`gpt-6-luna`), OpenRouter, Google Gemini, Ollama, **사내 OpenAI 호환 API 게이트웨이** 지원
  - 월별 USD 예산 하드 캡(`0` = 사내 무제한), 일일 한도, 기능별 포인트 순환 경제, 타인 글 첫 리액션 보상
  - 추론 강도(`reasoning_effort`)별 토큰·타임아웃 자동 확장, 커스텀 HTTP 헤더, 사내 사설 SSL(`verify=False`) 토글, 실시간 연결 테스트(`/admin/ai/test`)
- **런타임 운영 정책**: 재빌드 없이 DB에서 금지어 필터, 글/댓글 도배 방지 쿨다운, 자동 등업 기준, 감사 포인트 실시간 적용
- **재실행 가능한 DB 마이그레이션**: `./bin/goapi install`로 기존 데이터를 보존하면서 신규 테이블·컬럼을 멱등 반영

---

## 주요 환경 변수 (`.env.goapi` 또는 `.env`)

`NUBO_ENV_FILE`로 환경 파일 경로를 지정할 수 있습니다. (일반 설치는 NUBO의 `./bin/nubo setup`이 자동 생성합니다.)

| 항목 | 주요 변수 | 설명 |
| :--- | :--- | :--- |
| **서버** | `GOAPI_HOST`, `GOAPI_PORT`, `GOAPI_BASE`, `GOAPI_DOMAIN` | 기본 `127.0.0.1:3006`, 경로 `/nuboapi` |
| **DB** | `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASS`, `DB_NAME`, `DB_TABLE_PREFIX`, `DB_MAX_IDLE`, `DB_MAX_OPEN` | MySQL 8 / MariaDB 10.6+ (기본 풀 `25 / 50`) |
| **보안** | `ADMIN_ID`, `ADMIN_PW`, `JWT_SECRET_KEY`, `SIGNUP_MODE` | 최초 관리자 및 JWT 서명 키 |
| **업로드·로그** | `NUBO_UPLOAD_DIR`, `NUBO_SECURITY_LOG_DIR`, `NUBO_SECURITY_LOG_DAYS` | 업로드 경로 및 보안/방문 로그 경로 |
| **AI 게이트웨이** | `OPENAI_API_KEY`, `OPENAI_BASE_URL`, `OPENAI_PROVIDER`, `OPENAI_CUSTOM_HEADERS`, `OPENAI_INSECURE_SKIP_VERIFY`, `AI_WRITING_ENABLED`, `AI_WRITING_MODEL`, `AI_REASONING_EFFORT`, `AI_MONTHLY_BUDGET_USD` | OpenAI·OpenRouter·사내 호환 API 설정 (대부분 `/admin/ai`에서 실시간 변경 가능) |
| **이메일** | `RESEND_API_KEY`, `RESEND_FROM_EMAIL`, `RESEND_FROM_NAME` | 가입 인증·비밀번호 초기화·단체 메일 |

---

## 개발자용: 소스에서 직접 빌드 & 테스트

이 섹션은 GOAPI 자체를 수정하거나 기여하려는 개발자를 위한 안내입니다.

### 로컬 테스트
```bash
go vet ./...
go test -race ./...
```

### 공식 Ubuntu 22.04 호환 바이너리 빌드 (배포 시 필수)
호스트 OS의 glibc 버전 차이를 피하기 위해, **운영 서버용 공식 바이너리는 반드시 Docker 기반 빌드 스크립트로만 빌드**합니다.

```bash
./scripts/build-ubuntu22.sh
# 결과물: dist/nubo-runtime/bin/goapi 및 dist/nubo-runtime/lib/* (libvips 포함)
```

### 원격 서버 배포 스크립트
```bash
# 로컬 공식 빌드 + rsync 전송 + tmux 재시작 + 헬스체크/자동 롤백
# DB 구조가 바뀐 버전이면 DB를 백업한 뒤 --install을 추가합니다.
./scripts/deploy-goapi.sh --env-file .env.deploy
```

준비, 확인, 복구까지의 전체 순서는 **[운영 서버 배포 절차](https://github.com/sirini/nubo/blob/main/docs/REMOTE_DEPLOY.md)**에 있습니다.

전체 설치·스킨 커스터마이징·업데이트 안내는 **[NUBO 공식 문서](https://github.com/sirini/nubo#readme)**를 참고하세요.
