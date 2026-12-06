# CareerPilot

CareerPilot helps you turn a resume into a confirmed candidate profile, discover and compare jobs, tailor resumes, prepare for interviews, and track applications.

- [User guide](docs/users-guide.md) walks through the app.
- [Implementation framework](implementation_framework.md) covers architecture, data, API routes, and verification.
- [LinkedIn and batch setup](docs/linkedin-and-batch.md) covers provider configuration.

## Local setup

Install Go with the toolchain required by [go.mod](go.mod), Node.js 22.12+ or 24 LTS, and a running PostgreSQL server with the `psql` client.

### 1. Prepare PostgreSQL

For a fresh local database, run these commands from the project root. This example assumes your PostgreSQL role matches your shell user and authenticates over the socket in `/tmp`. Adjust the connection string for your setup.

```sh
createdb -h /tmp -p 5432 -U "$(id -un)" careerpilot
export DATABASE_URL="host=/tmp port=5432 dbname=careerpilot user=$(id -un)"

for migration in migrations/[0-9]*.sql; do
  psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f "$migration" || break
done
```

For an existing database, back it up and apply only missing migrations in filename order. For example, a database already at `008` needs `009` and `010`. Keep a record of applied migrations. The server does not run them on startup.

### 2. Start Go

In the terminal with `DATABASE_URL` set, run:

```sh
export PORT=8081
go run ./cmd/careerpilot 2>&1 | tee /tmp/careerpilot-go.log
```

Set optional variables in this same terminal before starting Go. Restart Go after changing them.

| Variable | Purpose |
| --- | --- |
| `GEMINI_API_KEY` | Enables Gemini-backed extraction, analysis, and tailoring. |
| `GEMINI_MODEL` | Overrides the model selected by the Gemini adapter. Set it to a model available to your API project. |
| `LINKEDIN_CLIENT_ID`, `LINKEDIN_CLIENT_SECRET`, `LINKEDIN_REDIRECT_URL` | Enable LinkedIn OAuth. The local callback is `http://localhost:5173/api/v1/auth/linkedin/callback` when registered and accepted by the LinkedIn app. |
| `PUBLIC_ORIGIN` | Production HTTPS origin without a trailing slash. Leave unset for loopback development. |

For zsh, enter secrets without adding their values to shell history:

```zsh
read -rs 'GEMINI_API_KEY?Gemini API key: '
printf '\n'
export GEMINI_API_KEY

read -r 'LINKEDIN_CLIENT_ID?LinkedIn Client ID: '
read -rs 'LINKEDIN_CLIENT_SECRET?LinkedIn Client Secret: '
printf '\n'
export LINKEDIN_CLIENT_ID LINKEDIN_CLIENT_SECRET
export LINKEDIN_REDIRECT_URL='http://localhost:5173/api/v1/auth/linkedin/callback'
```

Use only the blocks for the integrations you intend to enable. Keep credentials in the backend environment. These shell exports last for the terminal session.

### 3. Start the frontend

From the project root in a second terminal:

```sh
cd web
npm ci
npm run dev -- --port 5173 --strictPort
```

Open `http://localhost:5173`. Vite proxies `/api` to `http://127.0.0.1:8081` by default. If you change the Go port, set `CAREERPILOT_API_URL` in the Vite terminal before starting Vite.

### 4. Verify

```sh
curl -fsS http://localhost:8081/healthz
curl -fsS http://localhost:8081/readyz
```

Both should return `{"status":"ok"}`. Readiness checks the PostgreSQL connection. Sign in through the browser to verify the account flow and schema.

## Development checks

```sh
go test ./...
go vet ./...
npm --prefix web run build
```

Database integration tests use `CAREERPILOT_TEST_DATABASE_URL` and skip when it is unset. Point it at a separate migrated test database.
