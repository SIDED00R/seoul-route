import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/place/building_exit_store.dart';
import 'package:seoul_route/place/favorite_place.dart';
import 'package:seoul_route/place/place.dart';
import 'package:shared_preferences/shared_preferences.dart';

const _store = BuildingExitStore();

FavoritePlace _makeFavorite(String id, {double latitude = 37.55}) =>
    FavoritePlace(
      id: id,
      kind: FavoriteKind.custom,
      label: '장소',
      place: Place(
        name: '장소',
        address: '',
        latitude: latitude,
        longitude: 126.97,
      ),
    );

void main() {
  setUp(() => SharedPreferences.setMockInitialValues(<String, Object>{}));

  _registerTypicalTests();
  _registerStalePlaceTests();
}

void _registerTypicalTests() {
  test('BuildingExitStore loadCurrent after six measurements returns the '
      'middle of the last five', () async {
    final place = _makeFavorite('1');
    await _store.add(place, 30, favorites: [place]);
    await _store.add(place, 40, favorites: [place]);
    await _store.add(place, 600, favorites: [place]);
    await _store.add(place, 150, favorites: [place]);
    await _store.add(place, 170, favorites: [place]);
    await _store.add(place, 160, favorites: [place]);

    final record = (await _store.loadCurrent([place])).single;

    expect(record.seconds, [40, 600, 150, 170, 160]);
    expect(record.typicalSeconds, 160);
  });
}

void _registerStalePlaceTests() {
  test('BuildingExitStore loadCurrent after a favorite moved deletes its old '
      'record and keeps the others', () async {
    final before = _makeFavorite('1');
    final other = _makeFavorite('2', latitude: 37.5);
    await _store.add(before, 180, favorites: [before, other]);
    await _store.add(other, 60, favorites: [before, other]);
    final moved = _makeFavorite('1', latitude: 37.56);

    final current = await _store.loadCurrent([moved, other]);

    expect(current.map((record) => record.favoriteId), ['2']);
    // 지워졌으므로 옛 위치로 되돌려도 돌아오지 않는다.
    final restored = await _store.loadCurrent([before, other]);
    expect(restored.map((record) => record.favoriteId), ['2']);
  });

  test('BuildingExitStore add after a favorite moved starts over', () async {
    final before = _makeFavorite('1');
    await _store.add(before, 600, favorites: [before]);
    final moved = _makeFavorite('1', latitude: 37.56);

    await _store.add(moved, 60, favorites: [moved]);

    expect((await _store.loadCurrent([moved])).single.seconds, [60]);
  });
}
