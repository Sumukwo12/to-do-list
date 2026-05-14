# Next.js To-Do Frontend

This frontend talks to the Go API through Next.js rewrites.

Start the Go API from the project root:

```powershell
go run ./cmd/server
```

Then start the frontend:

```powershell
cd frontend
npm install
npm run dev
```

Open:

```text
http://localhost:3000
```

By default, Next.js proxies `/api/v1/...` to `http://localhost:8080`.
Set `API_URL` before `npm.cmd run dev` if your Go API runs somewhere else.
