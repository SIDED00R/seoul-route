package route

// mergeRepeatedVias 는 바로 앞 지점과 같은 곳(samePlace)인 경유지를 앞 지점에 합치고, 끝에서 도착지와 같은 곳인 경유지를 뺀
// 요청이다. OTP 는 두 끝이 같은 구간에 경로를 주지 않아(실측) 남겨 두면 구간별 탐색이 실패한다. 합친 경유지의 체류는 앞 지점에
// 더하고, 앞 지점이 출발지면 그만큼 늦게 출발한다.
func (p *Planner) mergeRepeatedVias(request PlanRequest) PlanRequest {
	origin := request.Origin
	origin.StayMinutes = 0 // 출발지에 적어 보낸 체류는 쓰지 않는다
	points := []Point{origin}
	var modes []SegmentMode
	for i, via := range request.Via {
		via.number = i + 1
		if last := &points[len(points)-1]; p.samePlace(*last, via, request.Modes[i]) {
			last.StayMinutes += via.StayMinutes
			continue
		}
		points = append(points, via)
		modes = append(modes, request.Modes[i])
	}
	modes = append(modes, request.Modes[len(request.Via)])
	for len(points) > 1 && p.samePlace(points[len(points)-1], request.Destination, modes[len(modes)-1]) {
		points, modes = points[:len(points)-1], modes[:len(modes)-1]
	}
	if stay := stayOf(points[0]); stay > 0 {
		depart := p.now()
		if request.Depart != nil {
			depart = *request.Depart
		}
		depart = depart.Add(stay)
		request.Depart = &depart
	}
	request.Via, request.Modes = points[1:], modes
	return request
}

// samePlace 는 두 지점 사이를 mode 로 찾을 때 두 끝이 같은지다. 좌표가 같거나, 역 ID 로 찾는 구간이면 같은 역이어도 같다.
func (p *Planner) samePlace(first, second Point, mode SegmentMode) bool {
	if first.Latitude == second.Latitude && first.Longitude == second.Longitude {
		return true
	}
	if !anchorsSegment(mode) {
		return false
	}
	station := p.anchor(first)
	return station != "" && station == p.anchor(second)
}
