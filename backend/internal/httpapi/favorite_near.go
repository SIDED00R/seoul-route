package httpapi

import (
	"context"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

// favoriteNearRadiusMeters: 현재 위치를 즐겨찾기 장소로 부르는 거리 상한(m). 아파트 동 즐겨찾기(카카오 장소 좌표)와 그 동
// 안에서 받은 현재 위치 사이 거리를 덮는 값이다(실측). 이웃 건물도 이 안에 들 수 있다.
// 즐겨찾기 건물 안에서 다른 이름이 나오면 늘리고, 이웃 건물에서 즐겨찾기 이름이 나오면 줄인다.
const favoriteNearRadiusMeters = 50

// favoriteNear 는 사용자 즐겨찾기 중 favoriteNearRadiusMeters 안에서 가장 가까운 곳의 장소 이름을 돌려준다.
// 없거나 조회에 실패하면 빈 문자열(이름은 건물·주소로 대신한다).
func (s *Server) favoriteNear(ctx context.Context, userID string, latitude, longitude float64) string {
	rows, err := s.DB.Query(ctx, `SELECT place_name, lat, lon FROM favorite_places WHERE user_id = $1`, userID)
	if err != nil {
		s.Log.Error("favorite near query", "err", err)
		return ""
	}
	defer rows.Close()
	name, best := "", float64(favoriteNearRadiusMeters)
	for rows.Next() {
		var favoriteName string
		var favoriteLatitude, favoriteLongitude float64
		if err := rows.Scan(&favoriteName, &favoriteLatitude, &favoriteLongitude); err != nil {
			s.Log.Error("favorite near scan", "err", err)
			return ""
		}
		if meters := geo.DistanceMeters(latitude, longitude, favoriteLatitude, favoriteLongitude); meters <= best {
			name, best = favoriteName, meters
		}
	}
	if err := rows.Err(); err != nil {
		s.Log.Error("favorite near rows", "err", err)
		return ""
	}
	return name
}
