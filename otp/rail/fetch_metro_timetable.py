"""서울교통공사 열차운행시각표 CSV를 내려받아 UTF-8로 저장한다."""

import argparse
import os
import sys

import data_portal

_DATASET_ID = "15098251"
_DATA_DIRECTORY = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "data")
_OUTPUT_PATH = os.path.join(_DATA_DIRECTORY, "seoul-metro-timetable.csv")


def main() -> int:
    argparse.ArgumentParser(description=__doc__).parse_args()
    with data_portal.open_current_file(_DATASET_ID) as response:
        raw = response.read()
    if not raw.startswith(b'"') and b"," not in raw[:200]:
        print(f"CSV 가 아닌 응답(데이터 번호 {_DATASET_ID})", file=sys.stderr)
        return 1
    text = raw.decode("cp949")
    with open(_OUTPUT_PATH, "w", encoding="utf-8", newline="") as f:
        f.write(text)
    print(f"{text.count(chr(10))}행 → {_OUTPUT_PATH}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
