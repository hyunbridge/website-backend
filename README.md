# Website Backend
 
개인 사이트 프론트엔드와 함께 동작하는 Go + Echo API 서버입니다.
 
관리자 인증, 블로그/프로젝트 콘텐츠 관리, 버전 이력, 홈 문서 편집, S3 애셋 업로드, CV 조회, Turnstile 캡챠 검증을 처리합니다.
 
## 실행
 
```bash
cp .env.example .env
# .env 편집 후
 
printf '%s\n' 'strong-password' | go run ./cmd/install -admin-email admin@example.com -admin-password-stdin
go run ./cmd/api
```
 
기본 주소는 `http://localhost:8080` 입니다.
 
## 환경 변수

`config.Load` / `ValidateForServer` 기준으로 서버 실행에 필요한 값은 아래와 같습니다.

| 변수 | 설명 |
|---|---|
| `POSTGRES_DSN` | PostgreSQL 연결 문자열 |
| `JWT_SECRET` | JWT 서명에 사용하는 비밀 키 |
| `POSTGRES_MAX_OPEN_CONNS` | PostgreSQL 최대 open connection 수 |
| `POSTGRES_MAX_IDLE_CONNS` | PostgreSQL 최대 idle connection 수 |
| `POSTGRES_CONN_MAX_LIFETIME` | PostgreSQL connection 최대 수명 |
| `ASSET_MAX_UPLOAD_BYTES` | 애셋 업로드 최대 크기 |

운영 환경(`APP_ENV=production`)에서는 `JWT_SECRET`와 `TURNSTILE_SECRET`를 실제 값으로 지정해야 하고, `CORS_ALLOWED_ORIGINS`는 `https://` origin만 허용됩니다. `S3_BUCKET`, `S3_ENDPOINT`, `S3_ACCESS_KEY`, `S3_SECRET_KEY`는 함께 설정해야 하며, 운영에서 S3를 쓰면 `S3_PUBLIC_BASE_URL`도 필요합니다. `ADMIN_BRIDGE_SECRET`와 `PROTECTED_EMAIL_TOKEN_SECRET`는 해당 기능을 켤 때만 필요하지만, 운영에서는 자리표시자 값을 쓰면 안 됩니다.

나머지는 `.env.example` 참고.
 
## 디렉터리
 
```
cmd/                    api, install 엔트리포인트
internal/app/           서버 조립
internal/auth/          JWT
internal/config/        환경 변수 로드
internal/http/          라우터, 핸들러, 미들웨어
internal/platform/      외부 연동 (S3, Turnstile 등)
internal/publiccontent/ 공개 읽기 서비스
internal/store/         PostgreSQL 저장소
api/                    OpenAPI 문서
```
 
## 주요 엔드포인트
 
공개:

```
GET  /healthz
GET  /api/v1/healthz
GET  /api/v1/system/info
GET  /api/v1/posts
GET  /api/v1/posts/:slug
GET  /api/v1/posts/versions/:versionId
GET  /api/v1/projects
GET  /api/v1/projects/:slug
GET  /api/v1/projects/versions/:versionId
GET  /api/v1/tags
GET  /api/v1/site/home
GET  /api/v1/site/export
POST /api/v1/contact/verify-turnstile
GET  /api/v1/contact/email-status
GET  /api/v1/cv/content
```
 
관리자 (`/api/v1/admin/`):
 
```
POST /login
GET  /me
GET  /dashboard
GET|PATCH /profile
POST /profile/password
GET  /posts, POST /posts
GET  /posts/:id, PATCH /posts/:id, DELETE /posts/:id
GET  /posts/:id/version-state
POST /posts/versions
GET  /posts/versions/:versionId, PATCH /posts/versions/:versionId
POST /posts/:id/current-version, /posts/:id/publish, /posts/:id/unpublish, /posts/:id/restore
GET  /posts/:id/versions
GET  /projects, POST /projects
GET  /projects/:id, PATCH /projects/:id, DELETE /projects/:id
GET  /projects/:id/version-state
POST /projects/versions
GET  /projects/versions/:versionId, PATCH /projects/versions/:versionId
POST /projects/:id/current-version, /projects/:id/publish, /projects/:id/unpublish, /projects/:id/restore
GET  /projects/:id/versions
GET  /tags, POST /tags
PATCH /tags/:id, DELETE /tags/:id
GET  /home
POST /home/save, /home/current-version, /home/publish, /home/restore
GET  /home/versions
GET  /profile, PATCH /profile
POST /profile/password
POST /assets/presign, /assets/complete, /assets/delete
```
 
자세한 스키마는 `api/openapi.yaml` 참고.
OpenAPI Generator 설정은 `api/oapi-codegen.yaml`에 있습니다.
 
## 개발
 
```bash
go test ./...
go vet ./...
go test -race ./...
go build ./...
gofmt -w .
```
 
## 라이선스
 
MIT
