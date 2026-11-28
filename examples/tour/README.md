# tour

A self-contained stack with a guided tour: Loom Inc, a made-up company whose
logs flow through the stack, and a web overlay that walks a new user through the
weft shell over them. The default api and web app carry none of it; this example
adds it through the api's `Extension` and the web app's `Extension`.

## Run

Check out `warp`, `warp-lua` and `weft-core` as siblings. Until the shell's wasm
bridge (`@kevlarcon/shellcore-wasm`) is published, the web image takes a private
npm token as a build secret:

    export CODEARTIFACT_AUTH_TOKEN=$(aws codeartifact get-authorization-token \
      --domain kevlarcon --domain-owner 289202785125 --region us-east-2 \
      --query authorizationToken --output text)
    docker compose up -d --build

Open http://localhost:25173. There is no sign-in: the api runs with `WEFT_AUTH=guest`, so every visitor is the one guest, which is fine for a machine nobody else reaches and wrong for anything shared. The seed needs a minute
or two after the first start: the producer's first lines make the three services,
and the files the lessons read are written once they exist. `docker compose down -v`
starts over.

## Test

    go test ./...                          # the tour, the seed, the producer
    (cd web && npm ci && npm test)         # the overlay and the state it reads
    go test -tags e2e ./e2e/ -v -timeout=20m   # against the running stack

The e2e test walks the whole tour with the lines the browser reports, after running
each lesson's command against the seeded data.

## Parts

- `tour/`: the lessons, the one row of progress in the stack's SQLite database, and
  the routes the overlay calls (`/api/tour`, `/api/tour/advance`, `/api/tour/dismiss`,
  `/api/tour/graduation-seen`, and `/api/shell/builtin`, which the browser's shell
  posts each finished line to). The graduation notice is a core notice, so the shell
  delivers it too.
- `stack/`: the deployment: SQLite for every store, git for tracked files, and a guest identity (no sign-in).
- `cmd/{api,coordinator,shard,compute}`: the processes. The api is the stock api with the tour's routes; the others are the stock ones over `stack/`.
- `seed/`, `cmd/seed`: a client of the running api. It mints the producer's env tokens,
  gives the three services their schema, and writes the scripts, crons, dashboard
  and notification config as files, with a history for `git log` to show.
- `cmd/loom-producer`, `deploy/`: six synthetic log streams (three apps, two envs) and
  the weftd that forwards them. The api/prod error rate follows a sine the
  `error-rate` cron charts.
- `web/`: the overlay, the welcome modal and the graduation banner, on core's `web/`
  (linked as `core-web`). `npm run dev` serves it on Vite, proxying `/api` to
  `WEFT_API_URL`.

## The lessons

`tour/lessons.go` is the one list. A lesson's command is typed into the shell for the
user; running it (exit 0) advances the tour. The web stages before the lessons
(namespaces, dashboards) and the exit after them are in `tour/state.go`.
