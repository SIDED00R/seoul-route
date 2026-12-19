import 'itinerary.dart';

/// 경로 목록 정렬 기준. 최소시간순은 화면에 보이는 분([Itinerary.minutes]) 오름차순, 추천순은 서버 순서(출발 대기 + 소요
/// + 환승 1회당 240초 + 따릉이 대여가 있으면 300초 점수, backend route/ranking.go). 전환 버튼은 이 순서로 놓인다.
enum ResultSort {
  fastest('최소시간순'),
  recommended('추천순');

  const ResultSort(this.label);
  final String label;
}

/// [sort] 기준으로 정렬한 새 목록. 최소시간순에서 표시 분이 같으면 추천순(서버 순서)을 유지한다.
List<Itinerary> sortItineraries(List<Itinerary> itineraries, ResultSort sort) {
  if (sort == ResultSort.recommended) return itineraries;
  final indexed = [
    for (var i = 0; i < itineraries.length; i++) (i, itineraries[i]),
  ];
  indexed.sort((first, second) {
    final byMinutes = first.$2.minutes.compareTo(second.$2.minutes);
    return byMinutes != 0 ? byMinutes : first.$1.compareTo(second.$1);
  });
  return [for (final (_, itinerary) in indexed) itinerary];
}
