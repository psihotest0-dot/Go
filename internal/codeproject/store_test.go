package codeproject

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
)

type env struct {
	*Store
	ctx    context.Context
	userID uuid.UUID
}

func newEnv(t *testing.T) *env {
	t.Helper()
	connString := dbtest.ConnString(t)
	t.Chdir("../..") // db.RunMigrations resolves "migrations" from the working directory
	require.NoError(t, db.RunMigrations(connString))
	database, err := db.Connect(context.Background(), connString)
	require.NoError(t, err)
	t.Cleanup(database.Close)
	e := &env{Store: NewStore(database), ctx: context.Background()}
	e.userID = e.newUser(t)
	return e
}

func (e *env) newUser(t *testing.T) uuid.UUID {
	t.Helper()
	user, err := e.db.Queries.CreateUser(e.ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, e.db.Pool, user.ID) })
	return user.ID
}

func (e *env) serve(user uuid.UUID, method, target string, body any) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	e.RegisterRoutes(mux)
	raw, ok := body.(string)
	if !ok {
		b, _ := json.Marshal(body)
		raw = string(b)
	}
	req := httptest.NewRequest(method, target, bytes.NewReader([]byte(raw)))
	if user != uuid.Nil {
		req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, user))
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestTheYesIsForTheFolderAndGoesWithTheProject(t *testing.T) {
	e := newEnv(t)
	put := func(user uuid.UUID, session, folder string) *Info {
		p := badge()
		p.Folder = folder
		info, err := e.Put(e.ctx, user, session, p)
		require.NoError(t, err)
		return info
	}
	assert.False(t, put(e.userID, "a", "C:/x").Allowed)
	put(e.userID, "b", "C:/x")
	require.NoError(t, e.Allow(e.ctx, e.userID, "C:/x"))
	assert.True(t, put(e.userID, "a", "C:/x").Allowed, "read again")
	assert.True(t, put(e.userID, "c", "C:/x").Allowed, "in another conversation")
	assert.False(t, put(e.userID, "a", "C:/y").Allowed, "another project")
	assert.False(t, put(e.newUser(t), "a", "C:/x").Allowed, "another person")

	p, err := e.Get(e.ctx, e.userID, "b")
	require.NoError(t, err)
	assert.True(t, p.Allowed)
	assert.Equal(t, "def count(n):\n    return n\n", p.Files[0].Text)
	assert.Equal(t, []string{"api.py"}, p.Files[1].Uses)

	for _, session := range []string{"b", "c"} {
		gone, err := e.Delete(e.ctx, e.userID, session)
		require.NoError(t, err)
		assert.True(t, gone)
	}
	assert.False(t, put(e.userID, "b", "C:/x").Allowed, "taken away everywhere, it is asked again")
}

func TestAProjectNobodyAsksAboutIsDropped(t *testing.T) {
	e := newEnv(t)
	for _, session := range []string{"old", "asked"} {
		_, err := e.Put(e.ctx, e.userID, session, badge())
		require.NoError(t, err)
	}
	_, err := e.db.SqlDB.Exec("UPDATE code_projects SET used_at = now() - interval '31 days', read_at = now() - interval '31 days' WHERE user_id = $1", e.userID)
	require.NoError(t, err)
	_, err = e.Get(e.ctx, e.userID, "asked")
	require.NoError(t, err)
	_, err = e.Put(e.ctx, e.userID, "new", badge())
	require.NoError(t, err)
	old, err := e.Info(e.ctx, e.userID, "old")
	require.NoError(t, err)
	assert.Nil(t, old)
	asked, err := e.Info(e.ctx, e.userID, "asked")
	require.NoError(t, err)
	assert.NotNil(t, asked)
}

func TestTheProjectGoesWithItsConversation(t *testing.T) {
	e := newEnv(t)
	for _, session := range []string{"archived", "deleted"} {
		_, err := e.Put(e.ctx, e.userID, session, badge())
		require.NoError(t, err)
		_, err = e.db.SqlDB.Exec("INSERT INTO messages (id, user_id, session_id, role, content) VALUES (gen_random_uuid(), $1, $2, 'user', 'здравей')", e.userID, session)
		require.NoError(t, err)
	}
	_, err := e.db.ArchiveSession(e.ctx, e.userID, "archived", "x")
	require.NoError(t, err)
	_, err = e.db.DeleteSession(e.ctx, e.userID, "deleted")
	require.NoError(t, err)
	for _, session := range []string{"archived", "deleted"} {
		info, err := e.Info(e.ctx, e.userID, session)
		require.NoError(t, err)
		assert.Nil(t, info, session)
	}
}

func TestTheAddressesOfAProject(t *testing.T) {
	e := newEnv(t)
	const at = "/chat/sessions/s1/project"
	assert.JSONEq(t, `{"project": null}`, e.serve(e.userID, http.MethodGet, at, nil).Body.String())

	rec := e.serve(e.userID, http.MethodPut, at, badge())
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "BADGE_SECONDS", "the answer never carries the code")
	var got struct{ Project map[string]any }
	require.NoError(t, json.Unmarshal(e.serve(e.userID, http.MethodGet, at, nil).Body.Bytes(), &got))
	assert.NotEmpty(t, got.Project["read_at"])
	delete(got.Project, "read_at")
	assert.Equal(t, map[string]any{"name": "Клиент", "folder": `C:\Клиент`, "digest": "d1", "files": 2.0, "lines": 13.0, "bytes": float64(len(badgeText) + 27), "left_out": 0.0, "allowed": false}, got.Project)
	assert.JSONEq(t, `{"project": null}`, e.serve(e.newUser(t), http.MethodGet, at, nil).Body.String(), "it is the person's")

	for name, c := range map[string]struct {
		target string
		body   any
		code   int
	}{
		"not JSON":        {at, "{", http.StatusBadRequest},
		"no files":        {at, Project{Name: "x", Folder: "x"}, http.StatusBadRequest},
		"an archived one": {"/chat/sessions/archived:1/project", badge(), http.StatusBadRequest},
		"too large":       {at, `{"name": "` + strings.Repeat("a", maxBodyBytes) + `"}`, http.StatusRequestEntityTooLarge},
	} {
		assert.Equal(t, c.code, e.serve(e.userID, http.MethodPut, c.target, c.body).Code, name)
	}
	assert.Equal(t, http.StatusUnauthorized, e.serve(uuid.Nil, http.MethodGet, at, nil).Code)

	for range 2 {
		assert.Equal(t, http.StatusNoContent, e.serve(e.userID, http.MethodDelete, at, nil).Code)
	}
	assert.JSONEq(t, `{"project": null}`, e.serve(e.userID, http.MethodGet, at, nil).Body.String())
}
