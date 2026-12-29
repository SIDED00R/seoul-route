-- 샘플 시점에 폰 기압 센서가 잰 기압(hPa). NULL 은 센서가 없는 폰이나 구버전 앱의 샘플이다.
-- 앱의 지상·지하 판정(app/lib/guide/sensing/underground_detector.dart) 기준값을 다시 맞추는 데만 쓴다.
ALTER TABLE traces
    ADD COLUMN pressure_hpa REAL;
