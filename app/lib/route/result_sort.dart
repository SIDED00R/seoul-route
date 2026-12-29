import '../itinerary/itinerary.dart';

/// 경로 목록 정렬 기준. 빠른 순은 화면에 보이는 분([Itinerary.minutes]) 오름차순, 추천 순은 서버가 준 순서
/// (backend route/ranking.go 의 점수)다. 고르는 목록은 이 순서로 놓인다.
enum ResultSort {
  fastest('빠른 순'),
  recommended('추천 순');

  const ResultSort(this.label);
  final String label;
}

/// [sort] 기준으로 정렬한 목록. 추천 순이면 받은 목록 그대로다. 빠른 순에서 표시 분이 같으면 추천 순(서버 순서)을 유지한다.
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
