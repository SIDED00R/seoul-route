package build

// addPilotRoutes 는 시각표로 대체되지 않는 파일럿 노선을 넣고, 레일포털로 대체되는 노선의 코드 → 파일럿 노선 이름을 돌려준다.
func addPilotRoutes(feed *feed, sources sources) map[string]string {
	pilotNames := map[string]string{}
	for _, row := range sources.subway.Routes {
		if sources.useMetro && metroReplacesRoute(row["route_id"]) {
			continue
		}
		if code := sources.kricLine(row["route_id"]); code != "" {
			if _, ok := pilotNames[code]; !ok {
				pilotNames[code] = row["route_short_name"]
			}
			continue
		}
		color := pilotColor(row["route_id"], row["route_short_name"])
		feed.routes = append(feed.routes, []string{row["route_id"], subwayAgencyID, row["route_short_name"],
			row["route_long_name"], "1", color, textColor(color)})
	}
	return pilotNames
}

// addPilotTrips 는 시각표로 대체되지 않는 파일럿 trip 과 그 정차를 넣고, 레일포털로 대체되는 노선의 코드 → 파일럿 정차역 집합을 돌려준다.
func addPilotTrips(feed *feed, sources sources, report *Report) map[string]map[string]bool {
	replaced := map[string]bool{}   // 시각표로 대체되는 파일럿 trip
	tripLine := map[string]string{} // 대체되는 파일럿 trip → 노선 코드(정차역 수집용)
	for _, trip := range sources.subway.Trips {
		if sources.useMetro && metroReplacesRoute(trip["route_id"]) {
			replaced[trip["trip_id"]] = true
			continue
		}
		if code := sources.kricLine(trip["route_id"]); code != "" {
			replaced[trip["trip_id"]] = true
			tripLine[trip["trip_id"]] = code
			continue
		}
		feed.trips = append(feed.trips, []string{trip["route_id"], "ALL", trip["trip_id"], "", "0"})
	}
	lineStopIDs := map[string]map[string]bool{}
	for _, stopTime := range sources.subway.StopTimes {
		if replaced[stopTime["trip_id"]] {
			if code := tripLine[stopTime["trip_id"]]; code != "" {
				if lineStopIDs[code] == nil {
					lineStopIDs[code] = map[string]bool{}
				}
				lineStopIDs[code][stopTime["stop_id"]] = true
			}
			continue
		}
		feed.stopTimes = append(feed.stopTimes, []string{stopTime["trip_id"], stopTime["arrival_time"],
			stopTime["departure_time"], stopTime["stop_id"], stopTime["stop_sequence"]})
	}
	report.PilotTripsReplacedCount = len(replaced)
	return lineStopIDs
}
