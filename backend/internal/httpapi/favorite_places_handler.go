package httpapi

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/SIDED00R/seoul-route/backend/internal/route"
)

const favoritePlacesLimit = 20

func isFavoriteKindConflict(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.ConstraintName == "favorite_places_home_work_idx"
}

// isInvalidUUID 는 경로의 id 가 UUID 형식이 아닐 때 Postgres 가 내는 22P02 다. 그런 id 의 행은 없으므로 404 로 답한다
// (다른 DB 오류는 500 그대로 — 장애를 "없음"으로 위장하지 않는다).
func isInvalidUUID(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}

type favoritePlace struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
	Place place  `json:"place"`
}

type favoritePlaceInput struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	Place place  `json:"place"`
}

func (in *favoritePlaceInput) normalize() error {
	in.Kind = strings.TrimSpace(in.Kind)
	in.Label = strings.TrimSpace(in.Label)
	in.Place.Name = strings.TrimSpace(in.Place.Name)
	in.Place.Address = strings.TrimSpace(in.Place.Address)
	in.Place.Category = strings.TrimSpace(in.Place.Category)
	if in.Kind != "home" && in.Kind != "work" && in.Kind != "custom" {
		return errors.New("kind 는 home·work·custom 중 하나")
	}
	if in.Label == "" || utf8.RuneCountInString(in.Label) > 20 {
		return errors.New("이름은 1~20자로 입력하세요")
	}
	if in.Place.Name == "" || utf8.RuneCountInString(in.Place.Name) > 100 {
		return errors.New("장소 이름은 1~100자")
	}
	latitude, longitude := in.Place.Latitude, in.Place.Longitude
	if math.IsNaN(latitude) || math.IsNaN(longitude) || math.IsInf(latitude, 0) || math.IsInf(longitude, 0) ||
		latitude < route.MinLatitude || latitude > route.MaxLatitude ||
		longitude < route.MinLongitude || longitude > route.MaxLongitude {
		return errors.New("서울·경기·인천 안의 장소 좌표가 필요하다")
	}
	return nil
}

func (s *Server) handleGetFavoritePlaces(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(r.Context(), `
		SELECT id, kind, label, place_name, address, category, lat, lon
		FROM favorite_places WHERE user_id = $1
		ORDER BY CASE kind WHEN 'home' THEN 0 WHEN 'work' THEN 1 ELSE 2 END, created_at`, userIDFrom(r.Context()))
	if err != nil {
		s.Log.Error("favorite places query", "err", err)
		writeError(w, http.StatusInternalServerError, "자주 가는 곳 조회 실패")
		return
	}
	defer rows.Close()
	out := []favoritePlace{}
	for rows.Next() {
		var favorite favoritePlace
		if err := rows.Scan(&favorite.ID, &favorite.Kind, &favorite.Label, &favorite.Place.Name, &favorite.Place.Address,
			&favorite.Place.Category, &favorite.Place.Latitude, &favorite.Place.Longitude); err != nil {
			s.Log.Error("favorite places scan", "err", err)
			writeError(w, http.StatusInternalServerError, "자주 가는 곳 조회 실패")
			return
		}
		out = append(out, favorite)
	}
	if err := rows.Err(); err != nil {
		s.Log.Error("favorite places rows", "err", err)
		writeError(w, http.StatusInternalServerError, "자주 가는 곳 조회 실패")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"favorites": out})
}

func decodeFavoriteInput(w http.ResponseWriter, r *http.Request) (favoritePlaceInput, bool) {
	var in favoritePlaceInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "요청 본문 오류")
		return in, false
	}
	if err := in.normalize(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return in, false
	}
	return in, true
}

func (s *Server) handleCreateFavoritePlace(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeFavoriteInput(w, r)
	if !ok {
		return
	}
	userID := userIDFrom(r.Context())
	transaction, err := s.DB.Begin(r.Context())
	if err != nil {
		s.Log.Error("favorite place begin", "err", err)
		writeError(w, http.StatusInternalServerError, "자주 가는 곳 추가 실패")
		return
	}
	defer transaction.Rollback(r.Context())
	if !s.lockUserUnderFavoriteLimit(w, r, transaction, userID) {
		return
	}
	var favorite favoritePlace
	err = transaction.QueryRow(r.Context(), `
		INSERT INTO favorite_places(user_id, kind, label, place_name, address, category, lat, lon)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id, kind, label, place_name, address, category, lat, lon`,
		userID, in.Kind, in.Label, in.Place.Name, in.Place.Address, in.Place.Category, in.Place.Latitude, in.Place.Longitude).
		Scan(&favorite.ID, &favorite.Kind, &favorite.Label, &favorite.Place.Name, &favorite.Place.Address,
			&favorite.Place.Category, &favorite.Place.Latitude, &favorite.Place.Longitude)
	if err != nil {
		if isFavoriteKindConflict(err) {
			writeError(w, http.StatusConflict, "집·회사는 각각 하나만 저장할 수 있습니다")
			return
		}
		s.Log.Error("favorite place insert", "err", err)
		writeError(w, http.StatusInternalServerError, "자주 가는 곳 추가 실패")
		return
	}
	if err := transaction.Commit(r.Context()); err != nil {
		s.Log.Error("favorite place commit", "err", err)
		writeError(w, http.StatusInternalServerError, "자주 가는 곳 추가 실패")
		return
	}
	writeJSON(w, http.StatusCreated, favorite)
}

// lockUserUnderFavoriteLimit 는 사용자 행을 잠그고 즐겨찾기가 한도 미만인지 본다. 아니면 오류 응답을 쓰고 false 를 돌려준다.
func (s *Server) lockUserUnderFavoriteLimit(
	w http.ResponseWriter,
	r *http.Request,
	transaction pgx.Tx,
	userID string,
) bool {
	var activeUser int
	err := transaction.QueryRow(r.Context(),
		`SELECT 1 FROM users WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, userID).Scan(&activeUser)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusUnauthorized, "사용자 없음")
		return false
	}
	if err != nil {
		s.Log.Error("favorite place lock user", "err", err)
		writeError(w, http.StatusInternalServerError, "자주 가는 곳 추가 실패")
		return false
	}
	var count int
	const countQuery = `SELECT count(*) FROM favorite_places WHERE user_id = $1`
	if err := transaction.QueryRow(r.Context(), countQuery, userID).Scan(&count); err != nil {
		s.Log.Error("favorite place count", "err", err)
		writeError(w, http.StatusInternalServerError, "자주 가는 곳 추가 실패")
		return false
	}
	if count >= favoritePlacesLimit {
		writeError(w, http.StatusConflict, "자주 가는 곳은 20개까지 저장할 수 있습니다")
		return false
	}
	return true
}

func (s *Server) handleUpdateFavoritePlace(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeFavoriteInput(w, r)
	if !ok {
		return
	}
	var favorite favoritePlace
	err := s.DB.QueryRow(r.Context(), `
		UPDATE favorite_places SET kind=$1,label=$2,place_name=$3,address=$4,category=$5,lat=$6,lon=$7,updated_at=now()
		WHERE id=$8 AND user_id=$9
		RETURNING id, kind, label, place_name, address, category, lat, lon`,
		in.Kind, in.Label, in.Place.Name, in.Place.Address, in.Place.Category, in.Place.Latitude, in.Place.Longitude,
		chi.URLParam(r, "id"), userIDFrom(r.Context())).
		Scan(&favorite.ID, &favorite.Kind, &favorite.Label, &favorite.Place.Name, &favorite.Place.Address,
			&favorite.Place.Category, &favorite.Place.Latitude, &favorite.Place.Longitude)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		writeError(w, http.StatusNotFound, "자주 가는 곳 없음")
		return
	}
	if err != nil {
		if isFavoriteKindConflict(err) {
			writeError(w, http.StatusConflict, "집·회사는 각각 하나만 저장할 수 있습니다")
			return
		}
		s.Log.Error("favorite place update", "err", err)
		writeError(w, http.StatusInternalServerError, "자주 가는 곳 수정 실패")
		return
	}
	writeJSON(w, http.StatusOK, favorite)
}

func (s *Server) handleDeleteFavoritePlace(w http.ResponseWriter, r *http.Request) {
	tag, err := s.DB.Exec(r.Context(), `DELETE FROM favorite_places WHERE id=$1 AND user_id=$2`,
		chi.URLParam(r, "id"), userIDFrom(r.Context()))
	if isInvalidUUID(err) {
		writeError(w, http.StatusNotFound, "자주 가는 곳 없음")
		return
	}
	if err != nil {
		s.Log.Error("favorite place delete", "err", err)
		writeError(w, http.StatusInternalServerError, "자주 가는 곳 삭제 실패")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "자주 가는 곳 없음")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
