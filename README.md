# Portfolio Lens

Portfolio Lens is a voice-first hackathon prototype for understanding the Indian equity shares you currently hold. It explains your current gain or loss, shows what a stock move means in rupees, and opens the dated evidence behind a follow-up. The public example uses fictional holdings.

## Run the public demo

Install [Docker with the Compose plugin](https://docs.docker.com/compose/install/). On macOS and Windows, start Docker Desktop and use Linux containers. On Linux, start Docker Engine. The first build needs internet access to download images and dependencies.

From the root of the cloned repository, run:

```bash
docker compose up --build
```

Open **http://127.0.0.1:5173**, click **Explore example**, and choose **Ask about my portfolio**. The container publishes port 5173 on the Docker host and serves the app on that port. Leave the Compose command running while you try it. No environment file, external account, API key, or database is needed for this typed demo. The [root environment template](.env.example) lists the optional port override.

If port 5173 is busy, choose a free port. For example, in Bash run `PORTFOLIO_LENS_PORT=5174 docker compose up --build` and open **http://127.0.0.1:5174**. In PowerShell set `$env:PORTFOLIO_LENS_PORT = "5174"` before running Compose. To remove the demo container, stop it and run `docker compose down`.

## Try the recorded conversation

Type these questions in the same conversation. The separately recorded walkthrough shows the spoken flow.

| Question | What to look for |
| --- | --- |
| **How is my portfolio performing?** | ₹17,220.00 invested and ₹17,522.40 current value. Open **Read full answer** to see the ₹302.40 gain on shares still held and the breakdown by stock. |
| **How much did ARBOR move today?** | In the example, ARBOR fell ₹4.80 per share (0.64%) from its previous close. Across 18 shares, that is ₹86.40 lower. |
| **Why did it move today?** | The app carries ARBOR into the follow-up. Open **Sources** for the dated fictional issuer update. The evidence leaves the cause of the price move unknown. |

## Voice and live data

The Compose launch runs the typed fictional example. For hands-free English voice, use the separate local developer setup below. Transcription requires your own **Groq API key** and browser microphone permission. Groq Whisper transcribes completed utterances and local **Piper** reads the checked answer aloud. Install Piper and a voice model, keep its `.onnx.json` next to the `.onnx` file, and set `PIPER_BINARY` and `PIPER_VOICE` in your private backend environment. [Voice setup](COMMANDS.md#groq-transcription)

Live holdings require an authorized **Angel One SmartAPI** setup. Local sign-in and saved conversations use optional **Postgres**. **Tavily** is optional for broader publisher search. Each service uses credentials configured privately on the backend. [Backend environment](COMMANDS.md#backend-environment) · [Database setup](COMMANDS.md#postgres-database-and-migrations)

The prototype covers current equity holdings, unrealized gain or loss, concentration, and individual stock moves. It does not place trades, provide buy or sell advice, or reconstruct historical portfolio returns.

### Verify with an authorized Angel One account

Configure your own SmartAPI setup using the [backend instructions](COMMANDS.md#backend-environment). Run the local developer setup below, then enter your broker login details directly in the connection screen. Use **Snapshot details** to check the source and capture time. Privately compare the holdings, costs, and quotes with Angel One, then use **Refresh** and **Disconnect** to check the session. Keep credentials and account data out of screenshots, recordings, and diagnostics.

## Develop locally

Use Go 1.22 or newer, Node 20.18 or newer, and npm. From the repository root, start Go in one terminal:

```bash
go -C backend run -buildvcs=false ./cmd/server
```

In another terminal, install dependencies and start Vite:

```bash
npm --prefix frontend ci
npm --prefix frontend run dev
```

Open **http://127.0.0.1:5173**. Vite forwards `/api` to the Go server on port 8080. If you need voice, account mode, or a live broker, copy [the placeholder template](backend/.env.example) to `backend/.env` and fill in only the settings you need. Keep that file local.

- `frontend/src` contains the React screens, voice capture, and API client.
- `backend/internal` contains the HTTP handlers, finance calculations, and provider adapters.
- `backend/internal/portfolio/example.json` is the shared fictional snapshot used by the browser and server.
- The Docker build compiles the frontend and Go binary, then serves the app and API together on the same local URL.

```bash
go -C backend test ./...
npm --prefix frontend run test:voice
npm --prefix frontend run build
```

See [COMMANDS.md](COMMANDS.md) for more local commands and [PROJECT_CONTEXT.md](PROJECT_CONTEXT.md) for project scope.
