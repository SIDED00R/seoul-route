// 열차를 타고 가는 것으로 보는 기준. 계획한 열차를 이미 탔는지(BoardingDetector)와 다른 열차를 탔는지(TransitDeviationDetector)가
// 같이 쓰므로 함께 재보정한다.

const trainAccuracyMeters = 50.0;
const trainMetersPerSecond = 3.0;

/// 열차 속도로 움직인 표본이 이만큼 이어져야 한다.
const requiredTrainFixCount = 2;

/// 탑승역·하차역에서 이 안은 출입구와 승강장 사이 도보일 수 있어 구간 넘김에 맡긴다. 출입구는 350m 안에서 가장 가까운
/// 승강장의 역에 붙인다(docs/gtfs-generator.md).
const stopClearMeters = 400.0;
