package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

var (
	// ErrDuplicateEmail is returned when registration reuses an existing email.
	ErrDuplicateEmail = errors.New("email already registered")
	// ErrNotFound is returned when a requested user, todo, or history row does not exist.
	ErrNotFound = errors.New("record not found")
)

const (
	// systemUserID owns todos created through the simple public /todos endpoint.
	systemUserID    = "00000000-0000-0000-0000-000000000000"
	systemUserEmail = "system@todo.local"
)

// User is the database model for an application account.
type User struct {
	ID           string    `json:"id" db:"id"`
	Name         string    `json:"name" db:"name"`
	Email        string    `json:"email" db:"email"`
	PasswordHash string    `json:"password_hash" db:"password_hash"`
	CreatedAt    time.Time `json:"created_at" db:"created_at"`
}

// Todo is the full database model used by authenticated todo routes.
type Todo struct {
	ID          string     `json:"id" db:"id"`
	UserID      string     `json:"user_id" db:"user_id"`
	Title       string     `json:"title" db:"title"`
	Description string     `json:"description" db:"description"`
	Completed   bool       `json:"completed" db:"completed"`
	Priority    string     `json:"priority" db:"priority"`
	DueDate     *time.Time `json:"due_date,omitempty" db:"due_date"`
	CreatedAt   time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at" db:"updated_at"`
}

// HistoryEvent records todo changes for the activity sidebar.
type HistoryEvent struct {
	ID        string    `json:"id" db:"id"`
	UserID    string    `json:"user_id" db:"user_id"`
	TodoID    string    `json:"todo_id" db:"todo_id"`
	Action    string    `json:"action" db:"action"`
	Title     string    `json:"title" db:"title"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
}

// TodoFilters contains optional list controls parsed from query parameters.
type TodoFilters struct {
	Page      int
	Limit     int
	Completed *bool
	Priority  string
	Query     string
	Sort      string
	Order     string
}

// TodoPage is a paginated response for authenticated todo lists.
type TodoPage struct {
	Items      []Todo `json:"items"`
	Page       int    `json:"page"`
	Limit      int    `json:"limit"`
	Total      int    `json:"total"`
	TotalPages int    `json:"total_pages"`
}

// DB wraps the SQL connection so store methods stay grouped together.
type DB struct {
	db *sql.DB
}

// Open connects to MySQL, verifies the connection, and runs schema migrations.
func Open(dsn string) (*DB, error) {
	sqlDB, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	if err := sqlDB.Ping(); err != nil {
		return nil, fmt.Errorf("ping database: %w", err)
	}

	store := &DB{db: sqlDB}

	if err := store.migrate(); err != nil {
		return nil, fmt.Errorf("migrate database: %w", err)
	}

	return store, nil
}

// migrate creates the tables needed by the API if they do not already exist.
func (db *DB) migrate() error {
	// Users store account information and password hashes.
	usersTable := `
		CREATE TABLE IF NOT EXISTS users (
			id VARCHAR(36) PRIMARY KEY,
			name VARCHAR(255) NOT NULL,
			email VARCHAR(255) UNIQUE NOT NULL,
			password_hash TEXT NOT NULL,
			created_at DATETIME NOT NULL
		)`

	// Todos belong to users and carry the richer task fields used by the frontend.
	todosTable := `
		CREATE TABLE IF NOT EXISTS todos (
			id VARCHAR(36) PRIMARY KEY,
			user_id VARCHAR(36) NOT NULL,
			title VARCHAR(255) NOT NULL,
			description TEXT,
			completed BOOLEAN DEFAULT FALSE,
			priority ENUM('low', 'medium', 'high') DEFAULT 'medium',
			due_date DATETIME NULL,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL,
			FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
			INDEX idx_user_id (user_id),
			INDEX idx_completed (completed),
			INDEX idx_priority (priority),
			INDEX idx_created_at (created_at)
		)`

	// History records create, update, and delete events for authenticated users.
	historyTable := `
		CREATE TABLE IF NOT EXISTS history (
			id VARCHAR(36) PRIMARY KEY,
			user_id VARCHAR(36) NOT NULL,
			todo_id VARCHAR(36) NOT NULL,
			action ENUM('created', 'updated', 'deleted') NOT NULL,
			title VARCHAR(255) NOT NULL,
			created_at DATETIME NOT NULL,
			FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
			INDEX idx_user_id (user_id),
			INDEX idx_created_at (created_at)
		)`

	tables := []string{usersTable, todosTable, historyTable}

	for _, table := range tables {
		if _, err := db.db.Exec(table); err != nil {
			return fmt.Errorf("create table: %w", err)
		}
	}

	return nil
}

// Close releases the underlying database connection pool.
func (db *DB) Close() error {
	return db.db.Close()
}

// CreateUser inserts a new account after checking for duplicate email addresses.
func (db *DB) CreateUser(name, email, passwordHash string) (User, error) {
	normalizedEmail := strings.ToLower(strings.TrimSpace(email))

	// Return a domain error instead of relying on database-specific duplicate errors.
	var count int
	err := db.db.QueryRow("SELECT COUNT(*) FROM users WHERE email = ?", normalizedEmail).Scan(&count)
	if err != nil {
		return User{}, fmt.Errorf("check email existence: %w", err)
	}
	if count > 0 {
		return User{}, ErrDuplicateEmail
	}

	now := time.Now().UTC()
	user := User{
		ID:           generateID(),
		Name:         strings.TrimSpace(name),
		Email:        normalizedEmail,
		PasswordHash: passwordHash,
		CreatedAt:    now,
	}

	_, err = db.db.Exec(`
		INSERT INTO users (id, name, email, password_hash, created_at)
		VALUES (?, ?, ?, ?, ?)`,
		user.ID, user.Name, user.Email, user.PasswordHash, user.CreatedAt)
	if err != nil {
		return User{}, fmt.Errorf("insert user: %w", err)
	}

	return user, nil
}

// UserByEmail loads a user account for login.
func (db *DB) UserByEmail(email string) (User, error) {
	var user User
	err := db.db.QueryRow(`
		SELECT id, name, email, password_hash, created_at
		FROM users WHERE email = ?`,
		strings.ToLower(strings.TrimSpace(email))).Scan(
		&user.ID, &user.Name, &user.Email, &user.PasswordHash, &user.CreatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, fmt.Errorf("query user by email: %w", err)
	}
	return user, nil
}

// UserByID loads a user by primary key, usually after token verification.
func (db *DB) UserByID(id string) (User, error) {
	var user User
	err := db.db.QueryRow(`
		SELECT id, name, email, password_hash, created_at
		FROM users WHERE id = ?`, id).Scan(
		&user.ID, &user.Name, &user.Email, &user.PasswordHash, &user.CreatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, fmt.Errorf("query user by id: %w", err)
	}
	return user, nil
}

// CreateTodo stores a new authenticated todo and writes a matching history event.
func (db *DB) CreateTodo(userID string, todo Todo) (Todo, error) {
	now := time.Now().UTC()
	todo.ID = generateID()
	todo.UserID = userID
	todo.CreatedAt = now
	todo.UpdatedAt = now

	tx, err := db.db.Begin()
	if err != nil {
		return Todo{}, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Keep todo creation and history creation in one transaction.
	_, err = tx.Exec(`
		INSERT INTO todos (id, user_id, title, description, completed, priority, due_date, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		todo.ID, todo.UserID, todo.Title, todo.Description, todo.Completed, todo.Priority, todo.DueDate, todo.CreatedAt, todo.UpdatedAt)
	if err != nil {
		return Todo{}, fmt.Errorf("insert todo: %w", err)
	}

	_, err = tx.Exec(`
		INSERT INTO history (id, user_id, todo_id, action, title, created_at)
		VALUES (?, ?, ?, 'created', ?, ?)`,
		generateID(), userID, todo.ID, todo.Title, now)
	if err != nil {
		return Todo{}, fmt.Errorf("insert history: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Todo{}, fmt.Errorf("commit transaction: %w", err)
	}

	return todo, nil
}

// ListTodos returns one page of todos owned by a specific user.
func (db *DB) ListTodos(userID string, filters TodoFilters) TodoPage {
	if filters.Page < 1 {
		filters.Page = 1
	}
	if filters.Limit < 1 {
		filters.Limit = 20
	}
	if filters.Limit > 100 {
		filters.Limit = 100
	}

	// Build a parameterized WHERE clause from the requested filters.
	whereParts := []string{"user_id = ?"}
	args := []interface{}{userID}

	if filters.Completed != nil {
		whereParts = append(whereParts, "completed = ?")
		args = append(args, *filters.Completed)
	}

	if filters.Priority != "" {
		whereParts = append(whereParts, "priority = ?")
		args = append(args, strings.ToLower(strings.TrimSpace(filters.Priority)))
	}

	if filters.Query != "" {
		query := strings.ToLower(strings.TrimSpace(filters.Query))
		whereParts = append(whereParts, "(LOWER(title) LIKE ? OR LOWER(description) LIKE ?)")
		args = append(args, "%"+query+"%", "%"+query+"%")
	}

	whereClause := strings.Join(whereParts, " AND ")

	// Count separately so the frontend can show pagination controls.
	var total int
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM todos WHERE %s", whereClause)
	err := db.db.QueryRow(countQuery, args...).Scan(&total)
	if err != nil {
		return TodoPage{Items: []Todo{}, Page: filters.Page, Limit: filters.Limit, Total: 0, TotalPages: 0}
	}

	// Only allow known column names in ORDER BY because placeholders cannot bind identifiers.
	sortField := "created_at"
	if filters.Sort != "" {
		switch filters.Sort {
		case "title", "completed", "priority", "due_date", "created_at", "updated_at":
			sortField = filters.Sort
		}
	}

	order := "DESC"
	if filters.Order == "asc" {
		order = "ASC"
	}

	orderClause := fmt.Sprintf("%s %s", sortField, order)

	// Read the requested page after filters and sort order have been finalized.
	offset := (filters.Page - 1) * filters.Limit
	query := fmt.Sprintf(`
		SELECT id, user_id, title, description, completed, priority, due_date, created_at, updated_at
		FROM todos WHERE %s ORDER BY %s LIMIT ? OFFSET ?`,
		whereClause, orderClause)

	args = append(args, filters.Limit, offset)
	rows, err := db.db.Query(query, args...)
	if err != nil {
		return TodoPage{Items: []Todo{}, Page: filters.Page, Limit: filters.Limit, Total: total, TotalPages: 0}
	}
	defer rows.Close()

	var todos []Todo
	for rows.Next() {
		var todo Todo
		err := rows.Scan(&todo.ID, &todo.UserID, &todo.Title, &todo.Description,
			&todo.Completed, &todo.Priority, &todo.DueDate, &todo.CreatedAt, &todo.UpdatedAt)
		if err != nil {
			continue
		}
		todos = append(todos, todo)
	}

	totalPages := 0
	if total > 0 {
		totalPages = (total + filters.Limit - 1) / filters.Limit
	}

	return TodoPage{
		Items:      todos,
		Page:       filters.Page,
		Limit:      filters.Limit,
		Total:      total,
		TotalPages: totalPages,
	}
}

// ListAllTodos returns public todos across users for the simple /todos endpoint.
func (db *DB) ListAllTodos(filters TodoFilters) []Todo {
	if filters.Page < 1 {
		filters.Page = 1
	}
	if filters.Limit < 1 {
		filters.Limit = 20
	}
	if filters.Limit > 100 {
		filters.Limit = 100
	}

	whereParts := []string{"1=1"}
	args := []interface{}{}

	if filters.Completed != nil {
		whereParts = append(whereParts, "completed = ?")
		args = append(args, *filters.Completed)
	}

	if filters.Priority != "" {
		whereParts = append(whereParts, "priority = ?")
		args = append(args, strings.ToLower(strings.TrimSpace(filters.Priority)))
	}

	if filters.Query != "" {
		query := strings.ToLower(strings.TrimSpace(filters.Query))
		whereParts = append(whereParts, "(LOWER(title) LIKE ? OR LOWER(description) LIKE ?)")
		args = append(args, "%"+query+"%", "%"+query+"%")
	}

	whereClause := strings.Join(whereParts, " AND ")

	sortField := "created_at"
	if filters.Sort != "" {
		switch filters.Sort {
		case "title", "completed", "priority", "due_date", "created_at", "updated_at":
			sortField = filters.Sort
		}
	}

	order := "DESC"
	if filters.Order == "asc" {
		order = "ASC"
	}

	orderClause := fmt.Sprintf("%s %s", sortField, order)
	offset := (filters.Page - 1) * filters.Limit
	query := fmt.Sprintf(`
		SELECT id, user_id, title, description, completed, priority, due_date, created_at, updated_at
		FROM todos WHERE %s ORDER BY %s LIMIT ? OFFSET ?`,
		whereClause, orderClause)

	args = append(args, filters.Limit, offset)
	rows, err := db.db.Query(query, args...)
	if err != nil {
		return []Todo{}
	}
	defer rows.Close()

	var todos []Todo
	for rows.Next() {
		var todo Todo
		err := rows.Scan(&todo.ID, &todo.UserID, &todo.Title, &todo.Description,
			&todo.Completed, &todo.Priority, &todo.DueDate, &todo.CreatedAt, &todo.UpdatedAt)
		if err != nil {
			continue
		}
		todos = append(todos, todo)
	}

	return todos
}

// ensureSystemUser creates or returns the shared owner used by public todos.
func (db *DB) ensureSystemUser() (string, error) {
	if _, err := db.UserByID(systemUserID); err == nil {
		return systemUserID, nil
	} else if !errors.Is(err, ErrNotFound) {
		return "", err
	}

	now := time.Now().UTC()
	_, err := db.db.Exec(`
		INSERT INTO users (id, name, email, password_hash, created_at)
		VALUES (?, ?, ?, ?, ?)`,
		systemUserID, "system", systemUserEmail, "system", now)
	if err != nil {
		return "", fmt.Errorf("create system user: %w", err)
	}
	return systemUserID, nil
}

// CreateTodoGlobal stores a public todo under the shared system user.
func (db *DB) CreateTodoGlobal(todo Todo) (Todo, error) {
	userID, err := db.ensureSystemUser()
	if err != nil {
		return Todo{}, err
	}

	now := time.Now().UTC()
	todo.ID = generateID()
	todo.UserID = userID
	todo.CreatedAt = now
	todo.UpdatedAt = now

	tx, err := db.db.Begin()
	if err != nil {
		return Todo{}, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Public todo creation still records history so deletes remain auditable.
	_, err = tx.Exec(`
		INSERT INTO todos (id, user_id, title, description, completed, priority, due_date, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		todo.ID, todo.UserID, todo.Title, todo.Description, todo.Completed, todo.Priority, todo.DueDate, todo.CreatedAt, todo.UpdatedAt)
	if err != nil {
		return Todo{}, fmt.Errorf("insert todo: %w", err)
	}

	_, err = tx.Exec(`
		INSERT INTO history (id, user_id, todo_id, action, title, created_at)
		VALUES (?, ?, ?, 'created', ?, ?)`,
		generateID(), userID, todo.ID, todo.Title, now)
	if err != nil {
		return Todo{}, fmt.Errorf("insert history: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Todo{}, fmt.Errorf("commit transaction: %w", err)
	}

	return todo, nil
}

// TodoByIDGlobal loads a todo without checking ownership for the public endpoint.
func (db *DB) TodoByIDGlobal(id string) (Todo, error) {
	var todo Todo
	err := db.db.QueryRow(`
		SELECT id, user_id, title, description, completed, priority, due_date, created_at, updated_at
		FROM todos WHERE id = ?`, id).Scan(
		&todo.ID, &todo.UserID, &todo.Title, &todo.Description, &todo.Completed,
		&todo.Priority, &todo.DueDate, &todo.CreatedAt, &todo.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Todo{}, ErrNotFound
		}
		return Todo{}, fmt.Errorf("query todo by id: %w", err)
	}
	return todo, nil
}

// DeleteTodoGlobal removes a public todo and records the delete action.
func (db *DB) DeleteTodoGlobal(id string) error {
	todo, err := db.TodoByIDGlobal(id)
	if err != nil {
		return err
	}

	tx, err := db.db.Begin()
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	_, err = tx.Exec("DELETE FROM todos WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete todo: %w", err)
	}

	_, err = tx.Exec(`
		INSERT INTO history (id, user_id, todo_id, action, title, created_at)
		VALUES (?, ?, ?, 'deleted', ?, ?)`,
		generateID(), todo.UserID, todo.ID, todo.Title, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("insert history: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}

// TodoByID loads one todo owned by a specific authenticated user.
func (db *DB) TodoByID(userID, id string) (Todo, error) {
	var todo Todo
	err := db.db.QueryRow(`
		SELECT id, user_id, title, description, completed, priority, due_date, created_at, updated_at
		FROM todos WHERE id = ? AND user_id = ?`, id, userID).Scan(
		&todo.ID, &todo.UserID, &todo.Title, &todo.Description, &todo.Completed,
		&todo.Priority, &todo.DueDate, &todo.CreatedAt, &todo.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Todo{}, ErrNotFound
		}
		return Todo{}, fmt.Errorf("query todo by id: %w", err)
	}
	return todo, nil
}

// UpdateTodo replaces an authenticated user's todo fields and writes history.
func (db *DB) UpdateTodo(userID, id string, patch Todo) (Todo, error) {
	// Load first so missing or cross-user todos return a clean domain error.
	current, err := db.TodoByID(userID, id)
	if err != nil {
		return Todo{}, err
	}

	// Apply the validated replacement values from the HTTP layer.
	current.Title = patch.Title
	current.Description = patch.Description
	current.Completed = patch.Completed
	current.Priority = patch.Priority
	current.DueDate = patch.DueDate
	current.UpdatedAt = time.Now().UTC()

	tx, err := db.db.Begin()
	if err != nil {
		return Todo{}, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	_, err = tx.Exec(`
		UPDATE todos SET title = ?, description = ?, completed = ?, priority = ?, due_date = ?, updated_at = ?
		WHERE id = ? AND user_id = ?`,
		current.Title, current.Description, current.Completed, current.Priority,
		current.DueDate, current.UpdatedAt, id, userID)
	if err != nil {
		return Todo{}, fmt.Errorf("update todo: %w", err)
	}

	_, err = tx.Exec(`
		INSERT INTO history (id, user_id, todo_id, action, title, created_at)
		VALUES (?, ?, ?, 'updated', ?, ?)`,
		generateID(), userID, id, current.Title, current.UpdatedAt)
	if err != nil {
		return Todo{}, fmt.Errorf("insert history: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Todo{}, fmt.Errorf("commit transaction: %w", err)
	}

	return current, nil
}

// DeleteTodo removes a user's todo and records the deleted title in history.
func (db *DB) DeleteTodo(userID, id string) error {
	// Load first so the history row can keep the title after deletion.
	todo, err := db.TodoByID(userID, id)
	if err != nil {
		return err
	}

	tx, err := db.db.Begin()
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	_, err = tx.Exec("DELETE FROM todos WHERE id = ? AND user_id = ?", id, userID)
	if err != nil {
		return fmt.Errorf("delete todo: %w", err)
	}

	_, err = tx.Exec(`
		INSERT INTO history (id, user_id, todo_id, action, title, created_at)
		VALUES (?, ?, ?, 'deleted', ?, ?)`,
		generateID(), userID, id, todo.Title, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("insert history: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}

// ListHistory returns recent todo changes for one authenticated user.
func (db *DB) ListHistory(userID string, limit int) []HistoryEvent {
	if limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	rows, err := db.db.Query(`
		SELECT id, user_id, todo_id, action, title, created_at
		FROM history WHERE user_id = ? ORDER BY created_at DESC LIMIT ?`,
		userID, limit)
	if err != nil {
		return []HistoryEvent{}
	}
	defer rows.Close()

	var events []HistoryEvent
	for rows.Next() {
		var event HistoryEvent
		err := rows.Scan(&event.ID, &event.UserID, &event.TodoID, &event.Action, &event.Title, &event.CreatedAt)
		if err != nil {
			continue
		}
		events = append(events, event)
	}

	return events
}

// generateID creates a UUID v4-like identifier without requiring another dependency.
func generateID() string {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		// Fall back to a timestamp-based ID if crypto rand fails.
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	// Set version (4) and variant bits to match the UUID layout.
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	return hex.EncodeToString(bytes)
}
