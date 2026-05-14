"use client";

import { FormEvent, useEffect, useMemo, useState } from "react";

// User matches the public user object returned by the auth endpoints.
type User = {
  id: string;
  name: string;
  email: string;
  created_at: string;
};

// Todo matches the richer authenticated todo shape returned by /api/v1/todos.
type Todo = {
  id: string;
  title: string;
  description: string;
  completed: boolean;
  priority: "low" | "medium" | "high";
  due_date?: string;
  created_at: string;
  updated_at: string;
};

// TodoPage is the paginated response used by the dashboard list.
type TodoPage = {
  items: Todo[];
  page: number;
  limit: number;
  total: number;
  total_pages: number;
};

// HistoryEvent powers the recent activity sidebar.
type HistoryEvent = {
  id: string;
  todo_id: string;
  action: "created" | "updated" | "deleted";
  title: string;
  created_at: string;
};

// TodoForm stores editable form values before they are converted for the API.
type TodoForm = {
  title: string;
  description: string;
  priority: "low" | "medium" | "high";
  completed: boolean;
  dueDate: string;
};

// emptyTodoForm is reused when the add/edit form needs to be reset.
const emptyTodoForm: TodoForm = {
  title: "",
  description: "",
  priority: "medium",
  completed: false,
  dueDate: "",
};

export default function Home() {
  // Authentication state controls whether the login form or dashboard is shown.
  const [mode, setMode] = useState<"login" | "register">("login");
  const [token, setToken] = useState("");
  const [user, setUser] = useState<User | null>(null);
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");

  // Todo, history, and form state drive the main dashboard.
  const [todos, setTodos] = useState<TodoPage>({
    items: [],
    page: 1,
    limit: 10,
    total: 0,
    total_pages: 0,
  });
  const [history, setHistory] = useState<HistoryEvent[]>([]);
  const [form, setForm] = useState<TodoForm>(emptyTodoForm);
  const [editing, setEditing] = useState<Todo | null>(null);

  // Filter and pagination state is mirrored into the API query string.
  const [filter, setFilter] = useState("all");
  const [priority, setPriority] = useState("all");
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(1);

  // Shared feedback state keeps the UI responsive during async work.
  const [message, setMessage] = useState("");
  const [loading, setLoading] = useState(false);

  // Progress is calculated from the currently visible page of todos.
  const progress = useMemo(() => {
    if (todos.items.length === 0) return 0;
    const done = todos.items.filter((todo) => todo.completed).length;
    return Math.round((done / todos.items.length) * 100);
  }, [todos]);

  // Restore a previous login so refreshing the browser keeps the session.
  useEffect(() => {
    const savedToken = localStorage.getItem("todo_token");
    const savedUser = localStorage.getItem("todo_user");
    if (!savedToken || !savedUser) return;

    try {
      setToken(savedToken);
      setUser(JSON.parse(savedUser) as User);
    } catch {
      localStorage.removeItem("todo_token");
      localStorage.removeItem("todo_user");
    }
  }, []);

  // Reload server data whenever the authenticated view or list controls change.
  useEffect(() => {
    if (!token) return;
    void refresh();
  }, [token, filter, priority, query, page]);

  // api centralizes fetch configuration, auth headers, and error normalization.
  async function api<T>(path: string, options: RequestInit = {}): Promise<T> {
    const response = await fetch(path, {
      ...options,
      headers: {
        "Content-Type": "application/json",
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
        ...options.headers,
      },
    });

    if (response.status === 204) return undefined as T;

    const payload = await response.json().catch(() => ({}));
    if (!response.ok) {
      const error = payload?.error?.message;
      throw new Error(typeof error === "string" ? error : "Request failed");
    }
    return payload as T;
  }

  // submitAuth handles both login and registration because their responses match.
  async function submitAuth(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setLoading(true);
    setMessage("");

    try {
      const payload = mode === "register" ? { name, email, password } : { email, password };
      const data = await api<{ token: string; user: User }>(`/api/v1/auth/${mode}`, {
        method: "POST",
        body: JSON.stringify(payload),
      });

      setToken(data.token);
      setUser(data.user);
      localStorage.setItem("todo_token", data.token);
      localStorage.setItem("todo_user", JSON.stringify(data.user));
      setPassword("");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Could not sign in");
    } finally {
      setLoading(false);
    }
  }

  // refresh loads todos and best-effort history for the current filters.
  async function refresh() {
    const params = new URLSearchParams({
      page: String(page),
      limit: "10",
      sort: "created_at",
      order: "desc",
    });
    if (filter !== "all") params.set("completed", filter);
    if (priority !== "all") params.set("priority", priority);
    if (query.trim()) params.set("q", query.trim());

    try {
      const todoPage = await api<TodoPage>(`/api/v1/todos?${params.toString()}`);
      setTodos(normalizeTodoPage(todoPage));

      try {
        const historyPage = await api<{ items: HistoryEvent[] }>("/api/v1/history?limit=12");
        setHistory(Array.isArray(historyPage.items) ? historyPage.items : []);
      } catch {
        setHistory([]);
      }
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Could not load data");
    }
  }

  // saveTodo creates a new todo or updates the todo currently being edited.
  async function saveTodo(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setLoading(true);
    setMessage("");

    const body = JSON.stringify({
      title: form.title,
      description: form.description,
      completed: form.completed,
      priority: form.priority,
      due_date: toRFC3339(form.dueDate),
    });

    try {
      if (editing) {
        await api<Todo>(`/api/v1/todos/${editing.id}`, { method: "PUT", body });
      } else {
        await api<Todo>("/api/v1/todos", { method: "POST", body });
      }
      setForm(emptyTodoForm);
      setEditing(null);
      await refresh();
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Could not save todo");
    } finally {
      setLoading(false);
    }
  }

  // toggleTodo flips completion while preserving the other editable fields.
  async function toggleTodo(todo: Todo) {
    const body = JSON.stringify({
      title: todo.title,
      description: todo.description,
      completed: !todo.completed,
      priority: todo.priority,
      due_date: todo.due_date ?? "",
    });
    await api<Todo>(`/api/v1/todos/${todo.id}`, { method: "PUT", body });
    await refresh();
  }

  // deleteTodo removes a task and then refreshes the list without a page reload.
  async function deleteTodo(todo: Todo) {
    await api<void>(`/api/v1/todos/${todo.id}`, { method: "DELETE" });
    await refresh();
  }

  // startEdit copies a todo into the form so the user can update it.
  function startEdit(todo: Todo) {
    setEditing(todo);
    setForm({
      title: todo.title,
      description: todo.description,
      completed: todo.completed,
      priority: todo.priority,
      dueDate: toDateTimeLocal(todo.due_date),
    });
  }

  // logout clears local storage and returns the UI to the auth screen.
  function logout() {
    setToken("");
    setUser(null);
    setTodos({ items: [], page: 1, limit: 10, total: 0, total_pages: 0 });
    setHistory([]);
    localStorage.removeItem("todo_token");
    localStorage.removeItem("todo_user");
  }

  // Unauthenticated users see the login/register panel first.
  if (!user) {
    return (
      <main className="authShell">
        <section className="authPanel">
          <div>
            <p className="eyebrow">Pure Go API + Next.js</p>
            <h1>To-Do List</h1>
            <p className="lead">
              Sign in to manage tasks, update progress, and review your activity
              history.
            </p>
          </div>

          <form className="authForm" onSubmit={submitAuth}>
            <div className="segmented">
              <button
                type="button"
                className={mode === "login" ? "active" : ""}
                onClick={() => setMode("login")}
              >
                Login
              </button>
              <button
                type="button"
                className={mode === "register" ? "active" : ""}
                onClick={() => setMode("register")}
              >
                Register
              </button>
            </div>

            {mode === "register" && (
              <label>
                Name
                <input
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  placeholder="Ada Lovelace"
                  minLength={2}
                  required
                />
              </label>
            )}

            <label>
              Email
              <input
                type="email"
                value={email}
                onChange={(event) => setEmail(event.target.value)}
                placeholder="ada@example.com"
                required
              />
            </label>

            <label>
              Password
              <input
                type="password"
                value={password}
                onChange={(event) => setPassword(event.target.value)}
                placeholder="At least 8 characters"
                minLength={8}
                required
              />
            </label>

            {message && <p className="error">{message}</p>}
            <button className="primaryButton" disabled={loading}>
              {loading ? "Working..." : mode === "login" ? "Login" : "Create account"}
            </button>
          </form>
        </section>
      </main>
    );
  }

  // Authenticated users see the full task dashboard.
  return (
    <main className="dashboard">
      <header className="topbar">
        <div>
          <p className="eyebrow">Welcome, {user.name}</p>
          <h1>Today&apos;s Tasks</h1>
        </div>
        <button className="ghostButton" onClick={logout}>
          Logout
        </button>
      </header>

      <section className="statsBand">
        <div>
          <span>{todos.total}</span>
          <p>Total tasks</p>
        </div>
        <div>
          <span>{progress}%</span>
          <p>Visible complete</p>
        </div>
        <div>
          <span>{history.length}</span>
          <p>Recent changes</p>
        </div>
      </section>

      <section className="workspace">
        <div className="mainColumn">
          <form className="todoForm" onSubmit={saveTodo}>
            <div className="formHeader">
              <h2>{editing ? "Update task" : "Add task"}</h2>
              {editing && (
                <button
                  type="button"
                  className="ghostButton"
                  onClick={() => {
                    setEditing(null);
                    setForm(emptyTodoForm);
                  }}
                >
                  Cancel
                </button>
              )}
            </div>

            <label>
              Title
              <input
                value={form.title}
                onChange={(event) => setForm({ ...form, title: event.target.value })}
                placeholder="Write the API tests"
                maxLength={120}
                required
              />
            </label>

            <label>
              Description
              <textarea
                value={form.description}
                onChange={(event) =>
                  setForm({ ...form, description: event.target.value })
                }
                placeholder="Short notes for this task"
                rows={3}
              />
            </label>

            <div className="formGrid">
              <label>
                Priority
                <select
                  value={form.priority}
                  onChange={(event) =>
                    setForm({
                      ...form,
                      priority: event.target.value as TodoForm["priority"],
                    })
                  }
                >
                  <option value="low">Low</option>
                  <option value="medium">Medium</option>
                  <option value="high">High</option>
                </select>
              </label>
              <label>
                Due
                <input
                  type="datetime-local"
                  value={form.dueDate}
                  onChange={(event) => setForm({ ...form, dueDate: event.target.value })}
                />
              </label>
            </div>

            <label className="checkboxRow">
              <input
                type="checkbox"
                checked={form.completed}
                onChange={(event) =>
                  setForm({ ...form, completed: event.target.checked })
                }
              />
              Completed
            </label>

            {message && <p className="error">{message}</p>}
            <button className="primaryButton" disabled={loading}>
              {loading ? "Saving..." : editing ? "Save changes" : "Add task"}
            </button>
          </form>

          <section className="listPanel">
            <div className="filters">
              <input
                value={query}
                onChange={(event) => {
                  setQuery(event.target.value);
                  setPage(1);
                }}
                placeholder="Search tasks"
              />
              <select
                value={filter}
                onChange={(event) => {
                  setFilter(event.target.value);
                  setPage(1);
                }}
              >
                <option value="all">All status</option>
                <option value="false">Open</option>
                <option value="true">Done</option>
              </select>
              <select
                value={priority}
                onChange={(event) => {
                  setPriority(event.target.value);
                  setPage(1);
                }}
              >
                <option value="all">All priority</option>
                <option value="high">High</option>
                <option value="medium">Medium</option>
                <option value="low">Low</option>
              </select>
            </div>

            <div className="todoList">
              {todos.items.length === 0 ? (
                <p className="emptyState">No tasks match the current view.</p>
              ) : (
                todos.items.map((todo) => (
                  <article className="todoItem" key={todo.id}>
                    <button
                      className={todo.completed ? "check done" : "check"}
                      onClick={() => void toggleTodo(todo)}
                      aria-label="Toggle task"
                    >
                      {todo.completed ? "" : ""}
                    </button>
                    <div>
                      <h3>{todo.title}</h3>
                      {todo.description && <p>{todo.description}</p>}
                      <div className="meta">
                        <span className={`badge ${todo.priority}`}>{todo.priority}</span>
                        {todo.due_date && <span>{formatDate(todo.due_date)}</span>}
                      </div>
                    </div>
                    <div className="actions">
                      <button onClick={() => startEdit(todo)}>Edit</button>
                      <button onClick={() => void deleteTodo(todo)}>Delete</button>
                    </div>
                  </article>
                ))
              )}
            </div>

            <div className="pagination">
              <button
                disabled={page <= 1}
                onClick={() => setPage((current) => Math.max(1, current - 1))}
              >
                Previous
              </button>
              <span>
                Page {todos.page} of {Math.max(todos.total_pages, 1)}
              </span>
              <button
                disabled={todos.total_pages === 0 || page >= todos.total_pages}
                onClick={() => setPage((current) => current + 1)}
              >
                Next
              </button>
            </div>
          </section>
        </div>

        <aside className="historyPanel">
          <h2>History</h2>
          {history.length === 0 ? (
            <p className="emptyState">Changes will appear here.</p>
          ) : (
            <ol>
              {history.map((event) => (
                <li key={event.id}>
                  <span className={`dot ${event.action}`} />
                  <div>
                    <strong>{event.action}</strong>
                    <p>{event.title}</p>
                    <time>{formatDate(event.created_at)}</time>
                  </div>
                </li>
              ))}
            </ol>
          )}
        </aside>
      </section>
    </main>
  );
}

// toRFC3339 converts the browser datetime-local value into the API's timestamp format.
function toRFC3339(value: string) {
  if (!value) return "";
  return new Date(value).toISOString();
}

// normalizeTodoPage protects the UI from malformed or partial API responses.
function normalizeTodoPage(page: TodoPage): TodoPage {
  return {
    items: Array.isArray(page.items) ? page.items : [],
    page: page.page || 1,
    limit: page.limit || 10,
    total: page.total || 0,
    total_pages: page.total_pages || 0,
  };
}

// toDateTimeLocal converts an API timestamp into an input[type=datetime-local] value.
function toDateTimeLocal(value?: string) {
  if (!value) return "";
  const date = new Date(value);
  const offset = date.getTimezoneOffset() * 60000;
  return new Date(date.getTime() - offset).toISOString().slice(0, 16);
}

// formatDate keeps displayed timestamps consistent across the dashboard.
function formatDate(value: string) {
  return new Intl.DateTimeFormat("en", {
    dateStyle: "medium",
    timeStyle: "short",
  }).format(new Date(value));
}
