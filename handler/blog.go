package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"demo-unique-id-generator/config"
	"demo-unique-id-generator/db"
	"demo-unique-id-generator/utils"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Blog struct {
	ID        int64     `json:"id"`
	AuthorID  int64     `json:"author_id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Published bool      `json:"published"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type CreateBlogInput struct {
	AuthorID  int64  `json:"author_id"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	Published bool   `json:"published"`
}

type UpdateBlogInput struct {
	Title     string `json:"title"`
	Content   string `json:"content"`
	Published bool   `json:"published"`
}

type BlogHandler struct {
	shards *db.ShardRouter
}

func NewBlogHandler(shards *db.ShardRouter) *BlogHandler {
	return &BlogHandler{shards: shards}
}

// findAuthorShard locates the shard holding the given author_id so the blog
// is stored alongside its author (preserving the local foreign key).
func (h *BlogHandler) findAuthorShard(ctx context.Context, authorID int64) (*pgxpool.Pool, error) {
	for _, pool := range h.shards.All() {
		var exists bool
		err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM authors WHERE id = $1)`, authorID).Scan(&exists)
		if err != nil {
			return nil, err
		}
		if exists {
			return pool, nil
		}
	}
	return nil, nil
}

func (h *BlogHandler) Create(w http.ResponseWriter, r *http.Request) {
	var in CreateBlogInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if in.AuthorID <= 0 || strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.Content) == "" {
		writeError(w, http.StatusBadRequest, "author_id, title, and content are required")
		return
	}

	pool, err := h.findAuthorShard(r.Context(), in.AuthorID)
	if err != nil {
		handleDBError(w, err, "author not found")
		return
	}
	if pool == nil {
		writeError(w, http.StatusBadRequest, "referenced author does not exist")
		return
	}

	var b Blog
	err = pool.QueryRow(r.Context(), `
		INSERT INTO blogs (id, author_id, title, content, published)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, author_id, title, content, published, created_at, updated_at
	`, utils.GenerateUniqueID(config.Conf.Server.WorkerID, config.Conf.Server.DatacenterID), in.AuthorID, in.Title, in.Content, in.Published).Scan(
		&b.ID, &b.AuthorID, &b.Title, &b.Content, &b.Published, &b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		handleDBError(w, err, "blog not found")
		return
	}

	writeJSON(w, http.StatusCreated, b)
}

func (h *BlogHandler) List(w http.ResponseWriter, r *http.Request) {
	var (
		hasAuthorFilter bool
		authorID        int64
	)
	if authorParam := r.URL.Query().Get("author_id"); authorParam != "" {
		parsed, err := strconv.ParseInt(authorParam, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid author_id query parameter")
			return
		}
		hasAuthorFilter = true
		authorID = parsed
	}

	blogs := make([]Blog, 0)
	for _, pool := range h.shards.All() {
		var (
			rows pgx.Rows
			err  error
		)
		if hasAuthorFilter {
			rows, err = pool.Query(r.Context(), `
				SELECT id, author_id, title, content, published, created_at, updated_at
				FROM blogs
				WHERE author_id = $1
				ORDER BY id
			`, authorID)
		} else {
			rows, err = pool.Query(r.Context(), `
				SELECT id, author_id, title, content, published, created_at, updated_at
				FROM blogs
				ORDER BY id
			`)
		}
		if err != nil {
			handleDBError(w, err, "blog not found")
			return
		}

		for rows.Next() {
			var b Blog
			if err := rows.Scan(
				&b.ID, &b.AuthorID, &b.Title, &b.Content, &b.Published, &b.CreatedAt, &b.UpdatedAt,
			); err != nil {
				rows.Close()
				handleDBError(w, err, "blog not found")
				return
			}
			blogs = append(blogs, b)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			handleDBError(w, err, "blog not found")
			return
		}
	}

	writeJSON(w, http.StatusOK, blogs)
}

func (h *BlogHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid blog id")
		return
	}

	for _, pool := range h.shards.All() {
		var b Blog
		err = pool.QueryRow(r.Context(), `
			SELECT id, author_id, title, content, published, created_at, updated_at
			FROM blogs
			WHERE id = $1
		`, id).Scan(&b.ID, &b.AuthorID, &b.Title, &b.Content, &b.Published, &b.CreatedAt, &b.UpdatedAt)
		if err == nil {
			writeJSON(w, http.StatusOK, b)
			return
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			handleDBError(w, err, "blog not found")
			return
		}
	}

	writeError(w, http.StatusNotFound, "blog not found")
}

func (h *BlogHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid blog id")
		return
	}

	var in UpdateBlogInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.Content) == "" {
		writeError(w, http.StatusBadRequest, "title and content are required")
		return
	}

	for _, pool := range h.shards.All() {
		var b Blog
		err = pool.QueryRow(r.Context(), `
			UPDATE blogs
			SET title = $1, content = $2, published = $3, updated_at = NOW()
			WHERE id = $4
			RETURNING id, author_id, title, content, published, created_at, updated_at
		`, in.Title, in.Content, in.Published, id).Scan(
			&b.ID, &b.AuthorID, &b.Title, &b.Content, &b.Published, &b.CreatedAt, &b.UpdatedAt,
		)
		if err == nil {
			writeJSON(w, http.StatusOK, b)
			return
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			handleDBError(w, err, "blog not found")
			return
		}
	}

	writeError(w, http.StatusNotFound, "blog not found")
}

func (h *BlogHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid blog id")
		return
	}

	for _, pool := range h.shards.All() {
		tag, err := pool.Exec(r.Context(), `DELETE FROM blogs WHERE id = $1`, id)
		if err != nil {
			handleDBError(w, err, "blog not found")
			return
		}
		if tag.RowsAffected() > 0 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}

	writeError(w, http.StatusNotFound, "blog not found")
}
