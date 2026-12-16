package handler

import (
	"errors"
	"hash/fnv"
	"net/http"
	"strings"
	"time"

	"demo-unique-id-generator/config"
	"demo-unique-id-generator/db"
	"demo-unique-id-generator/utils"

	"github.com/jackc/pgx/v5"
)

type Author struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Bio       string    `json:"bio"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type AuthorInput struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Bio   string `json:"bio"`
}

type AuthorHandler struct {
	shards *db.ShardRouter
}

func NewAuthorHandler(shards *db.ShardRouter) *AuthorHandler {
	return &AuthorHandler{shards: shards}
}

func hashKey(s string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return int64(h.Sum64() & 0x7fffffffffffffff)
}

func (h *AuthorHandler) Create(w http.ResponseWriter, r *http.Request) {
	var in AuthorInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Email) == "" {
		writeError(w, http.StatusBadRequest, "name and email are required")
		return
	}

	id := utils.GenerateUniqueID(config.Conf.Server.WorkerID, config.Conf.Server.DatacenterID)

	pool := h.shards.ShardFor(hashKey(in.Email))
	var a Author
	err := pool.QueryRow(r.Context(), `
		INSERT INTO authors (id, name, email, bio)
		VALUES ($1, $2, $3, $4)
		RETURNING id, name, email, bio, created_at, updated_at
	`, id, in.Name, in.Email, in.Bio).Scan(
		&a.ID, &a.Name, &a.Email, &a.Bio, &a.CreatedAt, &a.UpdatedAt,
	)
	if err != nil {
		handleDBError(w, err, "author not found")
		return
	}

	writeJSON(w, http.StatusCreated, a)
}

func (h *AuthorHandler) List(w http.ResponseWriter, r *http.Request) {
	authors := make([]Author, 0)
	for _, pool := range h.shards.All() {
		rows, err := pool.Query(r.Context(), `
			SELECT id, name, email, bio, created_at, updated_at
			FROM authors
			ORDER BY id
		`)
		if err != nil {
			handleDBError(w, err, "author not found")
			return
		}

		for rows.Next() {
			var a Author
			if err := rows.Scan(&a.ID, &a.Name, &a.Email, &a.Bio, &a.CreatedAt, &a.UpdatedAt); err != nil {
				rows.Close()
				handleDBError(w, err, "author not found")
				return
			}
			authors = append(authors, a)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			handleDBError(w, err, "author not found")
			return
		}
	}

	writeJSON(w, http.StatusOK, authors)
}

func (h *AuthorHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid author id")
		return
	}

	for _, pool := range h.shards.All() {
		var a Author
		err = pool.QueryRow(r.Context(), `
			SELECT id, name, email, bio, created_at, updated_at
			FROM authors
			WHERE id = $1
		`, id).Scan(&a.ID, &a.Name, &a.Email, &a.Bio, &a.CreatedAt, &a.UpdatedAt)
		if err == nil {
			writeJSON(w, http.StatusOK, a)
			return
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			handleDBError(w, err, "author not found")
			return
		}
	}

	writeError(w, http.StatusNotFound, "author not found")
}

func (h *AuthorHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid author id")
		return
	}

	var in AuthorInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Email) == "" {
		writeError(w, http.StatusBadRequest, "name and email are required")
		return
	}

	for _, pool := range h.shards.All() {
		var a Author
		err = pool.QueryRow(r.Context(), `
			UPDATE authors
			SET name = $1, email = $2, bio = $3, updated_at = NOW()
			WHERE id = $4
			RETURNING id, name, email, bio, created_at, updated_at
		`, in.Name, in.Email, in.Bio, id).Scan(
			&a.ID, &a.Name, &a.Email, &a.Bio, &a.CreatedAt, &a.UpdatedAt,
		)
		if err == nil {
			writeJSON(w, http.StatusOK, a)
			return
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			handleDBError(w, err, "author not found")
			return
		}
	}

	writeError(w, http.StatusNotFound, "author not found")
}

func (h *AuthorHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid author id")
		return
	}

	for _, pool := range h.shards.All() {
		tag, err := pool.Exec(r.Context(), `DELETE FROM authors WHERE id = $1`, id)
		if err != nil {
			handleDBError(w, err, "author not found")
			return
		}
		if tag.RowsAffected() > 0 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}

	writeError(w, http.StatusNotFound, "author not found")
}
