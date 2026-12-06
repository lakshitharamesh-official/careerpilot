# CareerPilot implementation framework

## Architecture

CareerPilot is a modular monolith. The React frontend uses TypeScript, Tailwind CSS, and Vite. A single Go application wires HTTP handlers, PostgreSQL access, provider adapters, and background workers. PostgreSQL persists account data, candidate facts, job analyses, resume versions, and the batch queue.

```text
Browser → React UI → same-origin /api → Go handlers → PostgreSQL
                                          ├─ Gemini adapter
                                          ├─ LinkedIn OIDC adapter
                                          ├─ public job feeds
                                          └─ PostgreSQL-backed batch workers
```

In development, Vite proxies API traffic. Production hosting must route the frontend and Go API through the same HTTPS origin, including the LinkedIn callback. Set `PUBLIC_ORIGIN` to that browser-facing origin.

## Repository map

| Path | Responsibility |
| --- | --- |
| [cmd/careerpilot](cmd/careerpilot) | Composition root, routes, and process lifecycle |
| [internal/auth](internal/auth) | Email authentication, sessions, LinkedIn login and account linking |
| [internal/profile](internal/profile) | Candidate facts, confirmation, experience, and LinkedIn export import |
| [internal/resume](internal/resume) | Upload, parsing, and resume review |
| [internal/discovery](internal/discovery) | Job source aggregation and filters |
| [internal/jobs](internal/jobs) | Saved jobs, scoring, keywords, versions, PDFs, and batch workers |
| [internal/jobexperience](internal/jobexperience), [internal/skillmention](internal/skillmention) | Experience and skill matching helpers |
| [internal/interview](internal/interview), [internal/tracker](internal/tracker) | Interview answers and application records |
| [internal/platform](internal/platform) | Provider adapters, document processing, and HTTP infrastructure |
| [migrations](migrations) | SQL schema and incremental changes |
| [web/src/features](web/src/features) | UI components organized by workflow |

## PostgreSQL model

| Area | Tables and relationships |
| --- | --- |
| Identity | `users` owns `sessions` and LinkedIn account links. `linkedin_oauth_flows` records short-lived authorization flow state. |
| Candidate profile | `candidate_profiles`, `profile_sources`, `skills`, `candidate_skills`, `experiences`, `education`, and `projects` store confirmed facts and their provenance. |
| Resumes | `resumes` and `resume_documents` hold uploaded resume records and documents. `resume_versions` holds saved variants associated with a source resume and job. |
| Jobs | `jobs`, `job_imports`, `job_skills`, and `job_matches` hold saved postings, imports, requirements, and match results. |
| Batch queue | `resume_batches` links a batch to a source resume. `resume_batch_items` links each item to a job and completed version. `resume_batch_limits` stores queue-wide rate-limit state. |
| Follow-up | `applications` tracks saved jobs and attached resume versions. `interview_answers` stores practice answers. |

Use the migration files as the schema reference. The [README](README.md#1-prepare-postgresql) shows migration order and local setup.

## API reference

Application routes are under `/api/v1`. The paths below omit that prefix. Protected routes use a session cookie and scope records to the authenticated user. Browser mutations go through origin validation.

| Workflow | Routes |
| --- | --- |
| Health | `GET /healthz` and `GET /readyz` at the server root |
| Account | `POST /auth/register`, `POST /auth/login`, `POST /auth/logout`, `GET /me` |
| LinkedIn OIDC | `GET /auth/linkedin/status`, `POST /auth/linkedin/start`, `GET /auth/linkedin/callback`, `POST /profile/linkedin/connect`, `DELETE /profile/linkedin` |
| Profile | `GET /profile`, `GET` and `PUT /profile/experience`, `POST /profile/linkedin/export`, `POST /profile/linkedin/export/{id}/confirm` |
| Resume intake | `GET` and `POST /resumes`, `GET /resumes/{id}`, `POST /resumes/{id}/extract`, `GET /resumes/{id}/draft`, `POST /resumes/{id}/confirm` |
| Discovery and matching | `GET /jobs/discover`, `GET` and `POST /jobs`, `POST /jobs/import`, `POST /jobs/discover/import`, `POST /jobs/{id}/matches`, `POST /jobs/{id}/matches/manual` |
| Tailoring and exports | `POST /resumes/{id}/tailor`, `GET` and `POST /resumes/{id}/versions`, `GET /resumes/{id}/versions/{versionId}/pdf`, `GET /resumes/{id}/versions/{versionId}/print` |
| Batch | `GET` and `POST /resume-batches`, `GET /resume-batches/{id}`, `GET /resume-batches/{id}/pdfs` |
| Follow-up | `GET /overview`, `GET /jobs/{id}/experience`, `GET /jobs/{id}/roadmap`, `GET /applications`, `GET /interview/practice` |

The complete route registration is in [main.go](cmd/careerpilot/main.go) and the [auth module](internal/auth). Request and response shapes are defined by Go handlers and consumed by the corresponding frontend features. [api.ts](web/src/lib/api.ts) contains shared client behavior.

## Workflow and data boundaries

- **Profile enrichment.** Resume extraction creates a reviewable draft. The user confirms facts before they become part of the profile. LinkedIn export import has its own preview and confirmation flow.
- **LinkedIn sign-in.** OIDC requests `openid`, `profile`, and `email`. The callback checks the authorization flow and verifies the ID token. Linking uses the LinkedIn subject and an authenticated connection flow. CareerPilot retains the account link without storing provider access or refresh tokens.
- **Job discovery.** CareerPilot queries configured public feeds. For a manually supplied LinkedIn listing, it analyzes user-supplied text and treats the URL as attribution. Discovery skill overlap and detailed compatibility have different inputs. Detailed compatibility uses evidence from the posting and confirmed candidate data.
- **Tailoring.** The Gemini adapter selects and orders existing resume sections for the target posting. CareerPilot assembles the draft from the original sections and validates the returned IDs. User edits are saved as resume content and need factual review before use.
- **Batch processing.** A batch accepts up to eight jobs. PostgreSQL leases cap processing at two concurrent items across workers. Interrupted leases can be recovered, provider delays persist, and each item has up to three attempts. Generated content and its completed queue state are stored in one transaction.
- **Documents and applications.** Resume versions support preview, PDF, and browser print. The batch ZIP includes completed PDFs. Users submit through the source posting and update CareerPilot's tracker.

## Verification

Run the [development checks](README.md#development-checks) for code changes. For queue, auth, and persistence changes, rerun the Go suite with `CAREERPILOT_TEST_DATABASE_URL` pointing to a separate migrated PostgreSQL database.

A browser smoke test starts with registration, resume upload, draft confirmation, and a job match. Then check a batch with two distinct postings, per-job progress, saved versions, the individual PDF, and the ZIP. Check a tracker update and a saved interview answer. Live LinkedIn approval and Gemini requests require configured provider accounts.
