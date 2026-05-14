package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"todoapi/internal/auth"
	"todoapi/internal/store"
)

type Server struct {
	db   *store.DB
	auth auth.Authenticator
}

type contextKey string

const userIDKey contextKey = "userID"

// NewServer wires the HTTP layer to the database and token authenticator.
func NewServer(db *store.DB, authenticator auth.Authenticator) *Server {
	return &Server{db: db, auth: authenticator}
}

// Routes registers public assignment endpoints, authenticated API endpoints, and middleware.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.health)
	mux.HandleFunc("/todos", s.todosHandler)
	mux.HandleFunc("/todos/", s.todoHandler)

	mux.HandleFunc("/api/v1/auth/register", s.register)
	mux.HandleFunc("/api/v1/auth/login", s.login)
	mux.Handle("/api/v1/todos", s.requireAuth(http.HandlerFunc(s.todoCollectionHandler)))
	mux.Handle("/api/v1/todos/", s.requireAuth(http.HandlerFunc(s.todoItemHandler)))
	mux.Handle("/api/v1/history", s.requireAuth(http.HandlerFunc(s.listHistory)))
	mux.HandleFunc("/", s.index)
	return cors(securityHeaders(mux))
}

// index returns a small API discovery response for the root path.
func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"name":    "Pure Go To-Do List API",
		"status":  "running",
		"version": "v1",
		"endpoints": []string{
			"GET /health",
			"POST /api/v1/auth/register",
			"POST /api/v1/auth/login",
			"GET /api/v1/todos",
			"POST /api/v1/todos",
			"GET /api/v1/todos/{id}",
			"PUT /api/v1/todos/{id}",
			"DELETE /api/v1/todos/{id}",
			"GET /todos",
			"POST /todos",
			"DELETE /todos/{id}",
			"GET /api/v1/history",
		},
	})
}

// health is a lightweight readiness endpoint.
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// register creates a user account and returns a token for immediate use.
func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var input registerRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	if problems := validateRegistration(input); len(problems) > 0 {
		writeError(w, http.StatusBadRequest, "validation_error", problems)
		return
	}

	hash, err := auth.HashPassword(input.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not hash password")
		return
	}

	user, err := s.db.CreateUser(input.Name, input.Email, hash)
	if errors.Is(err, store.ErrDuplicateEmail) {
		writeError(w, http.StatusConflict, "email_exists", "email is already registered")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create user")
		return
	}

	token, err := s.auth.Generate(user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create token")
		return
	}

	writeJSON(w, http.StatusCreated, authResponse{Token: token, User: publicUser(user)})
}

// login verifies credentials and returns a signed bearer token.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var input loginRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	if strings.TrimSpace(input.Email) == "" || strings.TrimSpace(input.Password) == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "email and password are required")
		return
	}

	user, err := s.db.UserByEmail(input.Email)
	if err != nil || !auth.VerifyPassword(input.Password, user.PasswordHash) {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "email or password is incorrect")
		return
	}

	token, err := s.auth.Generate(user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create token")
		return
	}

	writeJSON(w, http.StatusOK, authResponse{Token: token, User: publicUser(user)})
}

// listTodos returns the authenticated user's todos with optional filters.
func (s *Server) listTodos(w http.ResponseWriter, r *http.Request) {
	userID := currentUserID(r)
	filters := store.TodoFilters{
		Page:     intQuery(r, "page", 1),
		Limit:    intQuery(r, "limit", 20),
		Priority: r.URL.Query().Get("priority"),
		Query:    r.URL.Query().Get("q"),
		Sort:     r.URL.Query().Get("sort"),
		Order:    r.URL.Query().Get("order"),
	}
	if raw := r.URL.Query().Get("completed"); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation_error", "completed must be true or false")
			return
		}
		filters.Completed = &value
	}

	writeJSON(w, http.StatusOK, s.db.ListTodos(userID, filters))
}

// createTodo validates and stores a todo for the authenticated user.
func (s *Server) createTodo(w http.ResponseWriter, r *http.Request) {
	var input todoRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	todo, ok := validateTodoInput(w, input)
	if !ok {
		return
	}

	created, err := s.db.CreateTodo(currentUserID(r), todo)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create todo")
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

// todoCollectionHandler dispatches collection-level authenticated todo requests.
func (s *Server) todoCollectionHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.listTodos(w, r)
	case http.MethodPost:
		s.createTodo(w, r)
	case http.MethodOptions:
		w.WriteHeader(http.StatusNoContent)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	}
}

// todosHandler dispatches the simple public /todos assignment endpoint.
func (s *Server) todosHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.listPublicTodos(w, r)
	case http.MethodPost:
		s.createPublicTodo(w, r)
	case http.MethodOptions:
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// todoHandler dispatches simple public item-level todo requests.
func (s *Server) todoHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodDelete:
		s.deletePublicTodo(w, r)
	case http.MethodOptions:
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// listPublicTodos adapts the full todo model into the assignment shape: id and task.
func (s *Server) listPublicTodos(w http.ResponseWriter, r *http.Request) {
	todos := s.db.ListAllTodos(store.TodoFilters{Page: 1, Limit: 100})
	response := make([]publicTodoResponse, 0, len(todos))
	for _, todo := range todos {
		response = append(response, publicTodoResponse{ID: todo.ID, Task: todo.Title})
	}
	writeJSON(w, http.StatusOK, response)
}

// createPublicTodo accepts a simple task string and stores it under the shared system user.
func (s *Server) createPublicTodo(w http.ResponseWriter, r *http.Request) {
	var input publicTodoRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	task := strings.TrimSpace(input.Task)
	if task == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "task is required")
		return
	}

	created, err := s.db.CreateTodoGlobal(store.Todo{Title: task, Priority: "medium"})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create todo")
		return
	}
	writeJSON(w, http.StatusCreated, publicTodoResponse{ID: created.ID, Task: created.Title})
}

// deletePublicTodo deletes a todo through the simple public assignment endpoint.
func (s *Server) deletePublicTodo(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r, "/todos/")
	if id == "" {
		writeError(w, http.StatusNotFound, "not_found", "todo was not found")
		return
	}
	if err := s.db.DeleteTodoGlobal(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "todo was not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete todo")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// todoItemHandler dispatches item-level authenticated todo requests.
func (s *Server) todoItemHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.getTodo(w, r)
	case http.MethodPut:
		s.updateTodo(w, r)
	case http.MethodDelete:
		s.deleteTodo(w, r)
	case http.MethodOptions:
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// getTodo returns one todo owned by the authenticated user.
func (s *Server) getTodo(w http.ResponseWriter, r *http.Request) {
	todo, err := s.db.TodoByID(currentUserID(r), pathParam(r, "/api/v1/todos/"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "todo was not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load todo")
		return
	}
	writeJSON(w, http.StatusOK, todo)
}

// updateTodo replaces editable todo fields for the authenticated user.
func (s *Server) updateTodo(w http.ResponseWriter, r *http.Request) {
	var input todoRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	todo, ok := validateTodoInput(w, input)
	if !ok {
		return
	}

	updated, err := s.db.UpdateTodo(currentUserID(r), pathParam(r, "/api/v1/todos/"), todo)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "todo was not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update todo")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// deleteTodo removes a todo owned by the authenticated user.
func (s *Server) deleteTodo(w http.ResponseWriter, r *http.Request) {
	err := s.db.DeleteTodo(currentUserID(r), pathParam(r, "/api/v1/todos/"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "todo was not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete todo")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// listHistory returns recent create, update, and delete activity for the user.
func (s *Server) listHistory(w http.ResponseWriter, r *http.Request) {
	limit := intQuery(r, "limit", 20)
	writeJSON(w, http.StatusOK, map[string]any{
		"items": s.db.ListHistory(currentUserID(r), limit),
	})
}

// requireAuth verifies a bearer token and places the user id into the request context.
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			writeError(w, http.StatusUnauthorized, "missing_token", "authorization bearer token is required")
			return
		}
		userID, err := s.auth.Verify(strings.TrimPrefix(header, "Bearer "))
		if err != nil {
			writeError(w, http.StatusUnauthorized, "invalid_token", "token is invalid or expired")
			return
		}
		if _, err := s.db.UserByID(userID); err != nil {
			writeError(w, http.StatusUnauthorized, "invalid_token", "token user no longer exists")
			return
		}
		ctx := context.WithValue(r.Context(), userIDKey, userID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// cors allows the Next.js dev server to call this API from the browser.
func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "http://localhost:3000" || origin == "http://127.0.0.1:3000" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		} else {
			w.Header().Set("Access-Control-Allow-Origin", "http://localhost:3000")
		}
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// validateRegistration returns field-specific registration errors.
func validateRegistration(input registerRequest) map[string]string {
	problems := map[string]string{}
	if len(strings.TrimSpace(input.Name)) < 2 {
		problems["name"] = "name must be at least 2 characters"
	}
	if _, err := mail.ParseAddress(input.Email); err != nil {
		problems["email"] = "email must be valid"
	}
	if len(input.Password) < 8 {
		problems["password"] = "password must be at least 8 characters"
	}
	return problems
}

// validateTodoInput normalizes and validates the richer authenticated todo payload.
func validateTodoInput(w http.ResponseWriter, input todoRequest) (store.Todo, bool) {
	problems := map[string]string{}
	title := strings.TrimSpace(input.Title)
	priority := strings.ToLower(strings.TrimSpace(input.Priority))

	if title == "" {
		problems["title"] = "title is required"
	}
	if len(title) > 120 {
		problems["title"] = "title must be at most 120 characters"
	}
	if priority == "" {
		priority = "medium"
	}
	if priority != "low" && priority != "medium" && priority != "high" {
		problems["priority"] = "priority must be low, medium, or high"
	}

	var dueDate *time.Time
	if strings.TrimSpace(input.DueDate) != "" {
		parsed, err := time.Parse(time.RFC3339, input.DueDate)
		if err != nil {
			problems["due_date"] = "due_date must be RFC3339, for example 2026-05-13T10:00:00Z"
		} else {
			dueDate = &parsed
		}
	}

	if len(problems) > 0 {
		writeError(w, http.StatusBadRequest, "validation_error", problems)
		return store.Todo{}, false
	}

	return store.Todo{
		Title:       title,
		Description: strings.TrimSpace(input.Description),
		Completed:   input.Completed,
		Priority:    priority,
		DueDate:     dueDate,
	}, true
}

// decodeJSON reads a request body safely and rejects malformed or unknown fields.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "request body must be valid JSON")
		return false
	}
	return true
}

// writeJSON serializes a response and sets the correct content type.
func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// writeError keeps error responses consistent across handlers.
func writeError(w http.ResponseWriter, status int, code string, message any) {
	writeJSON(w, status, map[string]any{
		"error": map[string]any{
			"code":    code,
			"message": message,
		},
	})
}

// securityHeaders adds a few low-cost HTTP hardening headers.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// publicTodoRequest is the simple assignment create payload.
type publicTodoRequest struct {
	Task string `json:"task"`
}

// publicTodoResponse is the simple assignment todo response shape.
type publicTodoResponse struct {
	ID   string `json:"id"`
	Task string `json:"task"`
}

// currentUserID reads the authenticated user id from request context.
func currentUserID(r *http.Request) string {
	userID, _ := r.Context().Value(userIDKey).(string)
	return userID
}

// pathParam extracts the trailing id-like segment after a known route prefix.
func pathParam(r *http.Request, prefix string) string {
	path := strings.TrimPrefix(r.URL.Path, prefix)
	path = strings.Trim(path, "/")
	return path
}

// intQuery parses an integer query parameter with a fallback.
func intQuery(r *http.Request, key string, fallback int) int {
	value, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil {
		return fallback
	}
	return value
}

// publicUser removes sensitive fields such as password_hash from user responses.
func publicUser(user store.User) userResponse {
	return userResponse{
		ID:        user.ID,
		Name:      user.Name,
		Email:     user.Email,
		CreatedAt: user.CreatedAt,
	}
}

// registerRequest is the JSON body expected by the register endpoint.
type registerRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// loginRequest is the JSON body expected by the login endpoint.
type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// todoRequest is the richer authenticated todo create/update payload.
type todoRequest struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Completed   bool   `json:"completed"`
	Priority    string `json:"priority"`
	DueDate     string `json:"due_date"`
}

// authResponse is returned after successful registration or login.
type authResponse struct {
	Token string       `json:"token"`
	User  userResponse `json:"user"`
}

// userResponse is the public user shape sent to the frontend.
type userResponse struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}
