# Go + Next.js To-Do App

This project contains a Go REST API and a Next.js frontend for managing to-do
items. The backend stores data in MySQL and exposes both a simple assignment API
and a fuller authenticated API used by the frontend.

## Features

- Go backend API on `http://localhost:8080`
- Next.js frontend on `http://localhost:3000`
- MySQL database storage
- CORS configured for the local frontend
- Login and registration with bearer tokens
- Create, list, update, and delete todos
- Loading and error states in the frontend
- Task history for authenticated users

## Prerequisites

- Go 1.24 or newer
- Node.js and npm
- MySQL 5.7+ or MariaDB 10.0+
- XAMPP MySQL or a standalone MySQL server

## Database Setup

Start MySQL, then create the database:

```sql
CREATE DATABASE IF NOT EXISTS todoapi;
```

The Go server creates the required tables automatically when it starts.

Default local DSN:

```text
root:@tcp(localhost:3306)/todoapi?parseTime=true
```

## Run The Backend

From the project root:

```powershell
go run ./cmd/server
```

The API listens on `http://localhost:8080` by default.

Optional environment variables:

```powershell
$env:ADDR=":8080"
$env:DB_DSN="root:@tcp(localhost:3306)/todoapi?parseTime=true"
$env:TOKEN_SECRET="replace-with-a-long-random-secret"
go run ./cmd/server
```

## Run The Frontend

From the `frontend` folder:

```powershell
npm install
npm run dev
```

Open `http://localhost:3000`.

The frontend proxies API calls to the Go backend through `frontend/next.config.ts`.
Set `API_URL` if the backend runs somewhere else:

```powershell
$env:API_URL="http://localhost:8080"
npm run dev
```

## Simple Assignment API

These endpoints match the basic assignment requirements and do not require login.

### Get All Todos

```http
GET /todos
```

Response:

```json
[
  {
    "id": "todo-id",
    "task": "Buy milk"
  }
]
```

### Create A Todo

```http
POST /todos
Content-Type: application/json

{
  "task": "Buy milk"
}
```

Response:

```json
{
  "id": "todo-id",
  "task": "Buy milk"
}
```

### Delete A Todo

```http
DELETE /todos/{id}
```

Returns `204 No Content` when successful.

## Authenticated API

The frontend currently uses these richer `/api/v1` routes.

### Health

```http
GET /health
```

### Register

```http
POST /api/v1/auth/register
Content-Type: application/json

{
  "name": "Ada Lov",
  "email": "ada@example.com",
  "password": "strongpass123"
}
```

### Login

```http
POST /api/v1/auth/login
Content-Type: application/json

{
  "email": "sumu@example.com",
  "password": "strongpass123"
}
```

Both auth endpoints return:

```json
{
  "token": "signed-token",
  "user": {
    "id": "user-id",
    "name": "Ada Lovelace",
    "email": "ada@example.com",
    "created_at": "2026-05-13T10:00:00Z"
  }
}
```

Use the token for authenticated to-do routes:

```http
Authorization: Bearer signed-token
```

### List Todos

```http
GET /api/v1/todos?page=1&limit=20&completed=false&priority=high&q=ship&sort=created_at&order=desc
Authorization: Bearer signed-token
```

Supported query parameters:

- `page`: page number, default `1`
- `limit`: page size, default `20`, max `100`
- `completed`: `true` or `false`
- `priority`: `low`, `medium`, or `high`
- `q`: searches title and description
- `sort`: `title`, `completed`, `priority`, `due_date`, `created_at`, or `updated_at`
- `order`: `asc` or `desc`

### Create Todo

```http
POST /api/v1/todos
Authorization: Bearer signed-token
Content-Type: application/json

{
  "title": "Ship the project",
  "description": "Finish the API and frontend",
  "completed": false,
  "priority": "high",
  "due_date": "2026-05-20T09:00:00Z"
}
```

### Get One Todo

```http
GET /api/v1/todos/{id}
Authorization: Bearer signed-token
```

### Update Todo

```http
PUT /api/v1/todos/{id}
Authorization: Bearer signed-token
Content-Type: application/json

{
  "title": "Ship the project",
  "description": "API and frontend are complete",
  "completed": true,
  "priority": "high",
  "due_date": "2026-05-20T09:00:00Z"
}
```

### Delete Todo

```http
DELETE /api/v1/todos/{id}
Authorization: Bearer signed-token
```

### History

```http
GET /api/v1/history?limit=20
Authorization: Bearer signed-token
```

History records are written when authenticated tasks are created, updated, or
deleted.

## Notes

- Passwords are hashed with PBKDF2-HMAC-SHA256 and per-password random salts.
- Tokens are signed with HMAC-SHA256 and expire after 24 hours.
- Replace `TOKEN_SECRET` before using the app outside local development.
- If PowerShell blocks `npm run dev`, use `npm.cmd run dev`.
