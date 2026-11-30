# Together API

The backend for study groups in this Amgi fork. It runs on a home server (a Mac
mini) with Docker Compose:

| Service | What it does | Local port |
|---|---|---|
| `postgres` | All Together data | 127.0.0.1:5432 |
| `api` | The Together API (Go) | 127.0.0.1:8080 |
| `worker` | Push notifications, reminders, weekly recaps | — |
| `anki-sync` | Anki's own sync server, so each person's decks sync between devices | 127.0.0.1:8081 |
| `cloudflared` | Cloudflare Tunnel: public HTTPS without opening router ports (profile `tunnel`) | — |

Ports bind to loopback by default. Set `BIND_ADDR=0.0.0.0` in `.env` to let a phone on
the same Wi-Fi reach the stack directly, without a tunnel.

## Mac mini setup

1. Install [OrbStack](https://orbstack.dev) or Docker Desktop, and Go 1.24+ if you
   want to run things outside Docker.
2. `cp .env.example .env`, then set `POSTGRES_PASSWORD` and a `SYNC_USERn` line per friend.
3. `docker compose up -d --build` (the first `anki-sync` build compiles Anki's Rust sync
   server and takes a while).
4. Check it: `curl localhost:8080/healthz` → `{"ok":true,...}`.
5. Public access: create a tunnel in the Cloudflare dashboard (Zero Trust → Networks →
   Tunnels), copy its token into `CLOUDFLARE_TUNNEL_TOKEN`, add two public hostnames
   (`api.yourdomain` → `http://api:8080`, `sync.yourdomain` → `http://anki-sync:8080`),
   then `docker compose --profile tunnel up -d`.
6. In the app: Settings → Sync → custom server `https://sync.yourdomain/`, signing in
   with the `SYNC_USERn` credentials. On the LAN (step 5 skipped), use
   `http://<mac-mini>.local:8081/`, and `http://<mac-mini>.local:8080` for the Groups tab.

Keep the Mac mini from sleeping (System Settings → Energy → "Prevent automatic sleeping").

## Development

```bash
make tools                 # goose + sqlc
make generate              # after changing sql/
make migrate-up            # against DATABASE_URL
make run-api
make test-integration      # needs a throwaway database in TEST_DATABASE_URL
```

Run `go mod tidy` once after cloning: `go.sum` was assembled offline and may list a
few hashes that tidy prunes.

## Notes

- Cloudflare's free plan caps a request at 100 MB. A full sync of a very large
  collection (lots of audio) can exceed that; use Tailscale for those devices or
  sync once on the local network.
- Back up with `make backup` (pg_dump into `./backups`). The `anki-sync` volume holds
  everyone's collections; back it up too.
