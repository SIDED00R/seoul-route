package speed

// PriorTripCount 는 기본 속도에 부여하는 가상 trip 수다.
const PriorTripCount = 5.0

// Shrink 는 사용자 프로파일 속도 = (n0·μ0 + Σ v_trip) / (n0 + n). priorSpeedMetersPerSecond 는 수단 사전값
// (httpapi.PriorSpeedMetersPerSecond)이며 학습값과 같은 이동 중 속도다 — OTP 에 넣는
// route.DefaultWalkSpeedMetersPerSecond/DefaultBikeSpeedMetersPerSecond 는 이 값을 변환한 것이라 다르다.
func Shrink(priorSpeedMetersPerSecond, speedSumMetersPerSecond float64, count int) float64 {
	return (PriorTripCount*priorSpeedMetersPerSecond + speedSumMetersPerSecond) /
		(PriorTripCount + float64(count))
}
