package realtime

import (
	"context"

	"github.com/SIDED00R/seoul-route/backend/internal/railpattern"
)

// platformRide 는 승강장에서 타는 구간이다. line 의 station 에서 next 방면으로 가서 to 에 내린다.
type platformRide struct{ line, station, next, to string }

// boardableTrain 은 platformRide 에 탈 수 있는 열차다. service 는 운행 순서에서 찾은 급행 여부와 승강장 번호다.
type boardableTrain struct {
	SubwayTrain
	service railpattern.Service
}

// fetchBoardableTrains 는 ride 의 승강장에 올 열차 가운데 방면이 같고 내릴 역에 서는 열차다. 실시간 도착정보가 없는
// 노선이면 비어 있다. patterns 가 비어 있으면 다음 역 이름이 같은 열차를 모두 돌려준다.
func fetchBoardableTrains(
	ctx context.Context, subway *SubwayClient, patterns *railpattern.Index, ride platformRide,
) ([]boardableTrain, error) {
	id := subwayIDFor(ride.line)
	if id == "" {
		return nil, nil
	}
	trains, err := subway.FetchTrains(ctx, apiStationName(id, baseName(ride.station)))
	if err != nil {
		return nil, err
	}
	var boardable []boardableTrain
	for _, train := range trains {
		direction := gtfsStationName(id, train.NextStop)
		if train.SubwayID != id || direction == "" ||
			!patterns.SameDirection(ride.line, ride.station, ride.next, direction) {
			continue
		}
		service := patterns.FindService(railpattern.Train{Line: ride.line, Station: ride.station, Next: direction,
			Destination: gtfsStationName(id, train.Destination), Location: gtfsStationName(id, train.Location),
			Express: train.Express}, ride.to)
		if service.Stops {
			boardable = append(boardable, boardableTrain{train, service})
		}
	}
	return boardable, nil
}
