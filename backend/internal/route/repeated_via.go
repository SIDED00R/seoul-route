package route

// dropRepeatedVias 는 바로 앞 지점과 같은 곳인 경유지와, 끝에서 도착지와 같은 곳인 경유지를 뺀 목록이다. OTP 는 두 끝이
// 같은 구간에 경로를 주지 않아(실측) 남겨 두면 구간별 탐색이 실패한다.
func (p *Planner) dropRepeatedVias(request PlanRequest) []Point {
	points := []Point{request.Origin}
	for _, via := range request.Via {
		if !p.samePlace(points[len(points)-1], via) {
			points = append(points, via)
		}
	}
	for len(points) > 1 && p.samePlace(points[len(points)-1], request.Destination) {
		points = points[:len(points)-1]
	}
	return points[1:]
}

// samePlace 는 두 지점의 좌표가 같거나 같은 역으로 찾는지다.
func (p *Planner) samePlace(first, second Point) bool {
	if first.Latitude == second.Latitude && first.Longitude == second.Longitude {
		return true
	}
	station := p.anchor(first)
	return station != "" && station == p.anchor(second)
}
