# Chirpy

Chirpy is a small Go HTTP API for creating and managing short posts (“chirps”). It uses PostgreSQL for users, chirps, and refresh tokens, and includes JWT-based authentication and a Polka webhook for Chirpy Red upgrades.

> **Course project:** Chirpy was created as part of a [course](https://www.boot.dev/courses/learn-http-servers-golang) on [boot.dev](https://boot.dev). Chirpy is not a real product, and Polka is not a real service or product either.

## Requirements

- Go version specified in [`go.mod`](go.mod)
- PostgreSQL
- `psql` (for applying the database schema)

## Setup

1. Create a PostgreSQL database, for example:

   ```sh
   createdb chirpy
   ```

2. From the project root, apply the SQL schema files in order:

   ```sh
   for migration in sql/schema/*.sql; do
     psql "postgres://USER:PASSWORD@localhost:5432/chirpy?sslmode=disable" -f "$migration"
   done
   ```

   Replace `USER` and `PASSWORD` with your PostgreSQL credentials. If your password contains URL-special characters, URL-encode them in the connection string.

3. Create a `.env` file in the project root. `.env` is git-ignored and must not be committed:

   ```dotenv
   DB_URL=postgres://USER:PASSWORD@localhost:5432/chirpy?sslmode=disable
   PLATFORM=dev
   JWT_SECRET=replace-with-a-long-random-secret
   POLKA_KEY=replace-with-your-polka-webhook-key
   ```

   `DB_URL`, `JWT_SECRET`, and `POLKA_KEY` are required. `PLATFORM` defaults to `dev` if omitted; the reset endpoint is only enabled in dev mode.

4. Start the API:

   ```sh
   go run .
   ```

   The server listens on port `8080`. The static file server is available under `/app/`.

## Tests

Run all Go tests from the project root:

```sh
go test ./...
```

## API

JSON endpoints accept and return JSON unless noted. Authenticated endpoints expect `Authorization: Bearer <token>`; the Polka webhook uses `Authorization: ApiKey <key>`.

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/healthz` | Readiness check |
| `POST` | `/api/users` | Create a user (`email`, `password`) |
| `PUT` | `/api/users` | Update the authenticated user's email and password |
| `POST` | `/api/login` | Log in and receive an access token and refresh token |
| `POST` | `/api/refresh` | Exchange a refresh token for a new access token |
| `POST` | `/api/revoke` | Revoke a refresh token |
| `GET` | `/api/chirps` | List chirps; supports `sort=asc` or `sort=desc` and `author_id=<UUID>` query parameters |
| `GET` | `/api/chirps/{chirpID}` | Retrieve one chirp |
| `POST` | `/api/chirps` | Create a chirp (authenticated; body: `body`) |
| `DELETE` | `/api/chirps/{chirpID}` | Delete your own chirp (authenticated) |
| `POST` | `/api/polka/webhooks` | Process Polka webhooks; `user.upgraded` upgrades the referenced user |
| `GET` | `/admin/metrics` | View static-file request metrics |
| `POST` | `/admin/reset` | Delete users in dev mode only |
| `GET` | `/app/` | Serve static files from the project directory |

**Caution:** `POST /admin/reset` deletes all users when `PLATFORM=dev`. Chirps and refresh tokens associated with those users are also deleted through database cascades.
