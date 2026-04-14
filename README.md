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
 
최소한 아래 두 가지는 반드시 채워야 합니다.
 
| 변수 | 설명 |
|---|---|
| `POSTGRES_DSN` | PostgreSQL 연결 문자열 |
| `JWT_SECRET` | JWT 서명 키 |
 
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
GET  /api/v1/cv/pdf
GET  /api/v1/cv/pdf-cache-status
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
go build ./...
gofmt -w .
```
 
## 라이선스
 
MIT
