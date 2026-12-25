# OpenBot

## Quick Start

### Prerequisites

- Go 1.25+
- Node.js 22+ and pnpm
- Docker (required for running Bot containers)

### 1. Clone the repository

```sh
git clone <repository-url> openbot
cd openbot
```

### 2. Configure the development environment

Create a local configuration file and generate a JWT secret:

```sh
cp configs/dev.yaml.example configs/dev.yaml
```

Add a `jwt` section to `configs/dev.yaml`:

```yaml
jwt:
  secret: "replace-with-the-output-of-openssl-rand-base64-48"
```

You can generate a suitable secret with:

```sh
openssl rand -base64 48
```

### 3. Build the frontend

```sh
cd web
pnpm install --frozen-lockfile
pnpm build:server
cd ..
```

### 4. Start the server

```sh
go run ./cmd/web
```

The service starts on `http://localhost:8888` by default.

- Chat app: `http://localhost:8888/`
- Admin console: `http://localhost:8888/admin/`

Default administrator credentials are `openbot` / `openbot`. On the first login, you must change the default password before accessing the admin console.
