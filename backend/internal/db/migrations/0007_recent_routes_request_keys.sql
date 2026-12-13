-- 최근 경로에 남은 요청 본문의 키를 경로 요청의 새 키로 옮긴다(lat → latitude, lon → longitude, stay_min → stay_minutes).
-- 옛 키로 두면 앱이 좌표를 읽지 못해 (0, 0) 으로 다시 검색한다.
CREATE FUNCTION pg_temp.rename_point_keys(point JSONB) RETURNS JSONB LANGUAGE sql AS $$
    SELECT CASE WHEN jsonb_typeof(point) = 'object' THEN (
        SELECT COALESCE(jsonb_object_agg(
            CASE key
                WHEN 'lat' THEN 'latitude'
                WHEN 'lon' THEN 'longitude'
                WHEN 'stay_min' THEN 'stay_minutes'
                ELSE key
            END, value), '{}'::jsonb)
        FROM jsonb_each(point)
    ) ELSE point END
$$;

-- via 는 경유지가 없으면 JSON null 이다. 배열일 때만 원소를 순서대로 바꾼다.
UPDATE recent_routes
SET request = request || jsonb_build_object(
    'origin', pg_temp.rename_point_keys(request -> 'origin'),
    'destination', pg_temp.rename_point_keys(request -> 'destination'),
    'via', CASE WHEN jsonb_typeof(request -> 'via') = 'array' THEN (
        SELECT COALESCE(jsonb_agg(pg_temp.rename_point_keys(point) ORDER BY position), '[]'::jsonb)
        FROM jsonb_array_elements(request -> 'via') WITH ORDINALITY AS points(point, position)
    ) ELSE request -> 'via' END)
WHERE request ? 'origin' AND request ? 'destination' AND request ? 'via';

DROP FUNCTION pg_temp.rename_point_keys(JSONB);
