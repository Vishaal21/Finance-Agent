# Portfolio Lens commands

Run commands in Bash from the repository root unless a block says otherwise. Use separate terminals for the backend and frontend.

## Backend environment

Create your private environment file once, then fill in the values you need. The template has placeholders and the actual `backend/.env` is Git-ignored.

```bash
cp -n backend/.env.example backend/.env
chmod 600 backend/.env
```

For Postgres mode, generate an encryption key once in a private terminal and put the result in `PORTFOLIO_LENS_ENCRYPTION_KEY`. Keep the same key so the app can read saved broker credentials after a restart.

```bash
openssl rand -base64 32
```

The Go server reads `backend/.env` when started from `backend/`. Variables already exported in the shell take precedence. Load the file manually when a shell command needs its values, such as running migrations.

```bash
set -a
source backend/.env
set +a
```

Configure `ANGEL_ONE_LOCAL_IP`, `ANGEL_ONE_PUBLIC_IP`, and `ANGEL_ONE_MAC_ADDRESS` once for the backend host that makes live requests. With Postgres enabled, sign in to Portfolio Lens and enter the broker client code and API key. The flow without Postgres reads `ANGEL_ONE_API_KEY` from the backend environment. You can also enter that key for one terminal session using a hidden prompt.

```bash
read -rsp 'SmartAPI app key: ' ANGEL_ONE_API_KEY
printf '\n'
export ANGEL_ONE_API_KEY
```

For spoken answers, use the local AI Receptionist Piper installation. The default executable is `~/piper-tts/piper/piper`, and the default voice is `~/piper-tts/voices/en_US-lessac-medium.onnx`. If they live elsewhere, set `PIPER_BINARY` and `PIPER_VOICE` in the backend environment before starting Go.

## Groq transcription

Set `GROQ_API_KEY` in the private `backend/.env` and restart the Go server from `backend/` with `go run ./cmd/server`. That key enables both dictation and hands-free **Voice**. Go sends each completed recording to Groq's `whisper-large-v3-turbo`. The browser detects pauses with Silero, and the Go host plays replies with Piper. The typed **Explore example** works without a key. [Groq speech documentation](https://console.groq.com/docs/speech-to-text)

## Postgres database and migrations

Use **`portfolio_lens`** as the local database name. You can choose a different name and use it both when creating the database and in `DATABASE_URL`. The Go server opens an existing database. The commands below create the database and apply the schema separately.

Check that Postgres is accepting connections. On a Debian or Ubuntu installation, `pg_lsclusters` also shows the local cluster status. If the status is down, start your intended cluster before creating the database.

```bash
pg_isready -h 127.0.0.1 -p 5432
pg_lsclusters
```

For the Debian or Ubuntu cluster `18 main`, start it with the command below. Use the version and cluster name reported by `pg_lsclusters` if they differ.

```bash
sudo pg_ctlcluster 18 main start
```

Create the database once with a Postgres role that has permission to create databases. The command prompts for the role's password.

```bash
createdb -h 127.0.0.1 -p 5432 -U YOUR_POSTGRES_USER -W portfolio_lens
```

If that role cannot create databases, have a Postgres admin create `portfolio_lens` and make your app role the owner. On a local installation with the standard `postgres` admin account, use the following. Run `createuser` only if your app role does not exist yet.

```bash
sudo -u postgres createuser --pwprompt YOUR_POSTGRES_USER
sudo -u postgres createdb --owner=YOUR_POSTGRES_USER portfolio_lens
```

Once the database exists, fill in `DATABASE_URL` in `backend/.env`. Reload the file in the current shell after editing it. Apply each migration once in numerical order. Run only the migrations you have not yet applied. For example, if `001` through `003` are present, run only `004`.

```bash
set -a
source backend/.env
set +a

psql "${DATABASE_URL:?Set DATABASE_URL in backend/.env}" -v ON_ERROR_STOP=1 -f backend/migrations/001_user_broker_credentials.sql
psql "${DATABASE_URL:?Set DATABASE_URL in backend/.env}" -v ON_ERROR_STOP=1 -f backend/migrations/002_app_account_passwords.sql
psql "${DATABASE_URL:?Set DATABASE_URL in backend/.env}" -v ON_ERROR_STOP=1 -f backend/migrations/003_app_usernames.sql
psql "${DATABASE_URL:?Set DATABASE_URL in backend/.env}" -v ON_ERROR_STOP=1 -f backend/migrations/004_conversation_turns.sql
psql "${DATABASE_URL:?Set DATABASE_URL in backend/.env}" -v ON_ERROR_STOP=1 -f backend/migrations/005_conversation_replies.sql
psql "${DATABASE_URL:?Set DATABASE_URL in backend/.env}" -v ON_ERROR_STOP=1 -f backend/migrations/006_conversation_question_length.sql
```

If the first four migrations are already applied, run only `005_conversation_replies.sql` once to enable checked replies in saved conversations.

Apply `006_conversation_question_length.sql` after `005` so signed-in chat can save voice transcripts up to 500 characters.

Check that the connection reaches the intended database and the tables exist.

```bash
psql "${DATABASE_URL:?Set DATABASE_URL in backend/.env}" -c 'SELECT current_database();' -c '\dt'
```

## Backend with auto-reload

Install Air once per machine. Its current installation requirements are in the [Air docs](https://github.com/air-verse/air#readme).

```bash
GOBIN="$(go env GOPATH)/bin" go install github.com/air-verse/air@latest
```

Run this each development session. The server loads `.env` from the backend directory when it starts.

```bash
cd backend
"$(go env GOPATH)/bin/air" \
  --build.cmd "go build -buildvcs=false -o ./bin/server ./cmd/server" \
  --build.entrypoint "./bin/server"
```

An Air rebuild restarts the Go process and clears the Portfolio Lens sign-in and in-memory holdings snapshot. After signing back in on the same browser and local address, the app can reuse the valid broker access token saved encrypted in Postgres. Keep using the same database and encryption key.

To run Go directly:

```bash
cd backend
go run -buildvcs=false ./cmd/server
```

## Frontend with hot reload

Install dependencies on the first run and after the lockfile changes.

```bash
cd frontend
npm ci
```

Run this from the repository root in a separate terminal. If you are already inside `frontend`, run only the second line.

```bash
cd frontend
npm run dev
```

Open `http://localhost:5173` or `http://127.0.0.1:5173`. Vite forwards `/api` and the voice WebSocket upgrade to the backend on port 8080.

## Tests and builds

Backend commands from the repository root.

```bash
go -C backend test ./...
go -C backend test -race ./...
go -C backend vet ./...
go -C backend build -buildvcs=false ./...
```

For the Postgres integration test, set `PORTFOLIO_LENS_TEST_DATABASE_URL` to a disposable database where your role can create schemas. The test creates its own isolated schema.

```bash
go -C backend test -count=1 -run TestPostgresStorage ./internal/repository
```

Frontend commands from the repository root.

```bash
npm --prefix frontend run test:voice
cd frontend
npm ci
npm run typecheck
npm run build
```

## Health and port checks

```bash
curl --fail http://127.0.0.1:8080/api/health
curl --fail http://127.0.0.1:5173/api/health
lsof -nP -iTCP:8080 -sTCP:LISTEN
lsof -nP -iTCP:5173 -sTCP:LISTEN
```

If you need to restart one of your servers, stop it with Ctrl+C in the terminal that launched it.
