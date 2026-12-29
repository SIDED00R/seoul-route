import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';
import 'package:flutter/services.dart';
import 'package:flutter_map/flutter_map.dart';
import 'package:kakao_map_sdk/kakao_map_sdk.dart' as kakao;
import 'package:latlong2/latlong.dart';

kakao.LatLng toKakaoPoint(LatLng point) =>
    kakao.LatLng(point.latitude, point.longitude);

/// 표시 하나와, 그 표시가 보이기 시작하는 카카오 확대 단계.
typedef _LeveledMark = ({Marker mark, int level});

/// 카카오 지도 한 장 위의 선과 표시. 화면이 준 것과 지도에 있는 것을 견주어 바뀐 것만 SDK 에 옮긴다.
class KakaoMapOverlays {
  KakaoMapOverlays(this._map, {required this._pixelRatio});

  static const _closeUpLevel = 15;

  /// 그림자가 표시의 네모 밖으로 번지는 폭.
  static const _shadowMargin = 5.0;

  /// SDK 는 선 굵기와 무늬 그림을 화면 픽셀보다 이만큼 크게 그린다. 화면 밀도에 따라 1.6(420dpi)~1.75(560dpi)다(실측).
  static const _lineScale = 1.7;

  final kakao.KakaoMapController _map;
  final double _pixelRatio;

  List<Polyline> _lines = const [];
  List<_LeveledMark> _marks = const [];
  bool _drawing = false;
  bool _changedWhileDrawing = false;

  List<Polyline> _drawnLines = const [];
  final List<kakao.Route> _routes = [];
  List<_LeveledMark> _drawnMarks = const [];
  final List<kakao.Poi> _pois = [];
  final Map<(Key?, int), kakao.PoiStyle> _markStyles = {};
  final Map<(Color, double), kakao.KImage> _dots = {}; // 색과 굵기별 점선의 점

  /// 선과 표시를 바꾼다. 그리는 사이에 또 바뀌면 끝난 뒤 한 번 더 돌며 마지막 것을 옮긴다.
  Future<void> show({
    required List<Polyline> lines,
    required List<Marker> marks,
    required List<Marker> closeUpMarks,
  }) async {
    _lines = lines;
    _marks = [
      for (final mark in closeUpMarks) (mark: mark, level: _closeUpLevel),
      for (final mark in marks) (mark: mark, level: 0),
    ];
    if (_drawing) {
      _changedWhileDrawing = true;
      return;
    }
    _drawing = true;
    try {
      do {
        _changedWhileDrawing = false;
        await _drawLines(_map.routeLayer);
        await _drawMarks(_map.labelLayer);
      } while (_changedWhileDrawing);
    } on MissingPluginException {
      // 그리는 사이에 화면이 닫혀 지도가 없어졌다
    } finally {
      _drawing = false;
    }
  }

  Future<void> _drawLines(kakao.RouteController layer) async {
    final lines = _lines;
    if (listEquals(_drawnLines, lines)) return;
    _drawnLines = lines;
    for (final route in _routes) {
      await layer.removeRoute(route);
    }
    _routes.clear();
    for (final (index, line) in lines.indexed) {
      if (line.points.length < 2) continue;
      _routes.add(
        await layer.addRoute(
          line.points.map(toKakaoPoint).toList(),
          await _buildLineStyle(line),
          zOrder: kakao.RouteController.defaultZOrder + index,
        ),
      );
    }
  }

  /// 점선은 테두리 색의 이어진 선 위에 선 색의 점을 찍는다.
  Future<kakao.RouteStyle> _buildLineStyle(Polyline line) async {
    final unit = _pixelRatio / _lineScale;
    if (line.pattern == const StrokePattern.solid()) {
      return kakao.RouteStyle(
        line.color,
        line.strokeWidth * unit,
        strokeColor: line.borderColor,
        strokeWidth: line.borderStrokeWidth / 2 * unit,
      );
    }
    final dot = _dots[(line.color, line.strokeWidth)] ??= await _paint(
      DecoratedBox(
        decoration: BoxDecoration(shape: BoxShape.circle, color: line.color),
      ),
      Size.square((line.strokeWidth / _lineScale).ceilToDouble()),
    );
    return kakao.RouteStyle(
      line.borderStrokeWidth > 0 ? line.borderColor : Colors.transparent,
      (line.strokeWidth + line.borderStrokeWidth) * unit,
      pattern: kakao.RoutePattern(dot, 0),
    );
  }

  /// 표시의 모양과 개수가 그대로면 자리만 옮긴다. 안내 중에는 내 위치가 계속 바뀐다.
  Future<void> _drawMarks(kakao.LabelController layer) async {
    final before = _drawnMarks;
    final marks = _drawnMarks = _marks;
    if (listEquals(
      before.map(_readLook).toList(),
      marks.map(_readLook).toList(),
    )) {
      for (final (index, (:mark, level: _)) in marks.indexed) {
        if (mark.point != before[index].mark.point) {
          await _pois[index].move(toKakaoPoint(mark.point));
        }
      }
      return;
    }
    for (final poi in _pois) {
      await layer.removePoi(poi);
    }
    _pois.clear();
    for (final (index, leveled) in marks.indexed) {
      _pois.add(
        await layer.addPoi(
          toKakaoPoint(leveled.mark.point),
          style: _markStyles[_readLook(leveled)] ??= await _buildMarkStyle(
            leveled,
          ),
          rank: index,
        ),
      );
    }
  }

  static (Key?, int) _readLook(_LeveledMark leveled) =>
      (leveled.mark.child.key, leveled.level);

  Future<kakao.PoiStyle> _buildMarkStyle(_LeveledMark leveled) async {
    final (:mark, :level) = leveled;
    return kakao.PoiStyle(
      icon: await _paint(
        Padding(
          padding: const EdgeInsets.all(_shadowMargin),
          child: mark.child,
        ),
        Size(mark.width + _shadowMargin * 2, mark.height + _shadowMargin * 2),
      ),
      anchor: const kakao.KPoint(0.5, 0.5),
      // KImage 가 이미 화면 밀도에 맞춘 크기라 SDK 가 한 번 더 키우지 않게 한다.
      applyDpScale: false,
      iconTransition: const kakao.PoiTransition(
        entrance: kakao.Transition.none,
        exit: kakao.Transition.none,
      ),
      zoomLevel: level,
    );
  }

  /// 화면이 없을 때 그림을 만들면 OpenGL ES 로 그리는 기기에서 Flutter 엔진이 앱을 끈다(에뮬레이터 실측). 앱을 떠나거나
  /// 돌아오는 중에는 화면이 있는지 알 수 없어, 새 프레임이 화면에 그려진 뒤에 만든다. resumed 가 될 때까지 기다리면 화면
  /// 분할에서 다른 앱을 쓰는 동안 멈춘다.
  static Future<kakao.KImage> _paint(Widget child, Size size) async {
    if (WidgetsBinding.instance.lifecycleState != AppLifecycleState.resumed) {
      await _waitForDrawnFrame();
    }
    return kakao.KImage.fromWidget(child, size);
  }

  /// 지금 뒤에 시작한 프레임이 화면에 그려질 때까지 기다린다. 화면이 없어 그리지 못한 프레임은 엔진이 알리지 않는다.
  /// 알림은 1초까지 늦으므로 그 사이 앱이 숨었으면 돌아온 뒤의 프레임을 다시 기다린다.
  static Future<void> _waitForDrawnFrame() {
    final binding = WidgetsBinding.instance;
    int readFrameNumber() => binding.platformDispatcher.frameData.frameNumber;
    var last = readFrameNumber();
    final lifecycle = AppLifecycleListener(
      onShow: () => last = readFrameNumber(),
    );
    final drawn = Completer<void>();
    void onTimings(List<FrameTiming> timings) {
      if (!binding.framesEnabled || timings.last.frameNumber <= last) return;
      binding.removeTimingsCallback(onTimings);
      lifecycle.dispose();
      drawn.complete();
    }

    binding.addTimingsCallback(onTimings);
    binding.scheduleFrame();
    return drawn.future;
  }
}
