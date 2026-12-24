"""음성 안내 모델과 목소리를 받아 APK 에 담을 파일을 android/app/src/main/assets/voice 에 만든다.

모델은 Supertonic 3(OpenRAIL-M), 캐릭터 목소리의 조절값은 supertonic-voicelab(MIT)이다. 받은 파일은 커밋과 SHA-256 으로
고정한다. 이미 만든 파일은 다시 만들지 않고, 목소리는 assets/voices/voices.json 을 읽어 매번 새로 만든다.

    pip install numpy onnx onnxruntime
    python tool/build_voice_assets.py
"""

import hashlib
import io
import json
import shutil
import tempfile
import urllib.request
from pathlib import Path

import numpy as np
import onnx
from onnxruntime.quantization import QuantType, quantize_dynamic

_MODEL_URL = "https://huggingface.co/Supertone/supertonic-3/resolve/724fb5abbf5502583fb520898d45929e62f02c0b"
_ADJUSTMENT_URL = (
    "https://raw.githubusercontent.com/franciscocarloserra/supertonic-voicelab/e3a92e1473b85426b220cafdefa98043228218fb"
)
_APPLICATION_DIRECTORY = Path(__file__).resolve().parent.parent
_OUTPUT_DIRECTORY = _APPLICATION_DIRECTORY / "android/app/src/main/assets/voice"

_COPIED_FILES = {
    "unicode_indexer.json": "9bf7346e43883a81f8645c81224f786d43c5b57f3641f6e7671a7d6c493cb24f",
    "duration_predictor.onnx": "c3eb91414d5ff8a7a239b7fe9e34e7e2bf8a8140d8375ffb14718b1c639325db",
    "vocoder.onnx": "085de76dd8e8d5836d6ca66826601f615939218f90e519f70ee8a36ed2a4c4ba",
}
# 보코더는 압축하면 잡음이 되어 원본을 쓴다.
_QUANTIZED_FILES = {
    "text_encoder.onnx": "c7befd5ea8c3119769e8a6c1486c4edc6a3bc8365c67621c881bbb774b9902ff",
    "vector_estimator.onnx": "883ac868ea0275ef0e991524dc64f16b3c0376efd7c320af6b53f5b780d7c61c",
}
_BASE_VOICES = {
    "F1": "bbdec6ee00231c2c742ad05483df5334cab3b52fda3ba38e6a07059c4563dbc2",
    "F2": "7c722c6a72707b1a77f035d67f0d1351ba187738e06f7683e8c72b1df3477fc6",
    "F3": "12f6ef2573baa2defa1128069cb59f203e3ab67c92af77b42df8a0e3a2f7c6ab",
    "F4": "c2fa764c1225a76dfc3e2c73e8aa4f70d9ee48793860eb34c295fff01c2e032b",
    "F5": "45966e73316415626cf41a7d1c6f3b4c70dbc1ba2bee5c1978ef0ce33244fc8d",
    "M1": "e35604687f5d23694b8e91593a93eec0e4eca6c0b02bb8ed69139ab2ea6b0a5b",
    "M2": "b76cbf62bac707c710cf0ae5aba5e31eea1a6339a9734bfae33ab98499534a50",
    "M3": "ea1ac35ccb91b0d7ecad533a2fbd0eec10c91513d8951e3b25fbba99954e159b",
    "M4": "ca8eefad4fcd989c9379032ff3e50738adc547eeb5e221b82593a6d7b3bac303",
    "M5": "dd22b92740314321f8ae11c5e87f8dd60d060f15dd3a632b5adf77f471f77af2",
}
_ADJUSTMENTS = {
    "age": "f2b93ecb647bbb8eb16ec429807d6d7492fa5502cd784760eee72e43c3c0f7bd",
    "arousal": "1b3f95ee31328b88c7943ecda20d4c5fe496d4b7092b3958bae5a6b797b035a3",
    "shrill": "b741e4251e30544b426ca29dc7fdb45b35ef2219c9217acb86a40f0947eac3e4",
}


def _download(url: str, sha256: str) -> bytes:
    with urllib.request.urlopen(url, timeout=60) as response:
        content = response.read()
    actual = hashlib.sha256(content).hexdigest()
    if actual != sha256:
        raise RuntimeError(f"받은 파일이 고정한 것과 다릅니다: {url} ({actual})")
    return content


def _write(path: Path, content: bytes) -> None:
    """쓰다 멈춘 파일이 완성본으로 남지 않게 다른 이름으로 쓴 뒤 바꾼다."""
    partial = path.with_suffix(path.suffix + ".partial")
    partial.write_bytes(content)
    partial.replace(path)


def _quantize(content: bytes) -> bytes:
    """행렬곱과 합성곱의 가중치를 8비트로 줄인다. 채널별 합성곱은 ONNX Runtime CPU 커널이 없어 그대로 둔다."""
    model = onnx.load_from_string(content)
    depthwise = [
        node.name
        for node in model.graph.node
        if node.op_type == "Conv" and any(field.name == "group" and field.i != 1 for field in node.attribute)
    ]
    with tempfile.TemporaryDirectory() as directory:
        source, target = Path(directory, "source.onnx"), Path(directory, "target.onnx")
        source.write_bytes(content)
        quantize_dynamic(
            source,
            target,
            weight_type=QuantType.QUInt8,
            per_channel=True,
            op_types_to_quantize=["MatMul", "Conv"],
            nodes_to_exclude=depthwise,
        )
        return target.read_bytes()


def _build_model() -> None:
    for name, sha256 in (_COPIED_FILES | _QUANTIZED_FILES).items():
        path = _OUTPUT_DIRECTORY / name
        if path.exists():
            continue
        print(f"받는 중: {name}", flush=True)
        content = _download(f"{_MODEL_URL}/onnx/{name}", sha256)
        _write(path, _quantize(content) if name in _QUANTIZED_FILES else content)


def _load_base_voice(name: str) -> dict[str, np.ndarray]:
    document = json.loads(_download(f"{_MODEL_URL}/voice_styles/{name}.json", _BASE_VOICES[name]))
    return {
        "timbre": np.array(document["style_ttl"]["data"], dtype=np.float32),
        "duration": np.array(document["style_dp"]["data"], dtype=np.float32),
    }


def _load_adjustment(name: str) -> dict[str, np.ndarray]:
    content = _download(f"{_ADJUSTMENT_URL}/vectors/mix_{name}.npz", _ADJUSTMENTS[name])
    with np.load(io.BytesIO(content)) as arrays:
        return {"timbre": arrays["ttl"], "duration": arrays["dp"]}


def _mix(
    recipe: dict, base_voices: dict[str, dict[str, np.ndarray]], adjustments: dict[str, dict[str, np.ndarray]]
) -> dict[str, np.ndarray]:
    voice = dict(base_voices[recipe["base"]])
    if blend := recipe.get("blend"):
        other = base_voices[blend["with"]]
        voice["timbre"] = voice["timbre"] + blend["ratio"] * (other["timbre"] - voice["timbre"])
        voice["duration"] = other["duration"] if blend["ratio"] >= 0.5 else voice["duration"]
    for name, amount in recipe.get("adjustments", {}).items():
        voice = {part: values + amount * adjustments[name][part] for part, values in voice.items()}
    # 모델은 행마다 길이가 1인 벡터를 받는다.
    return {part: values / np.linalg.norm(values, axis=-1, keepdims=True) for part, values in voice.items()}


def _build_voices() -> None:
    """목소리마다 음색(50×256)과 말 길이(8×16)를 이어 붙인 little-endian float32 파일을 만든다."""
    recipes = json.loads((_APPLICATION_DIRECTORY / "assets/voices/voices.json").read_text(encoding="utf-8"))
    base_voices = {name: _load_base_voice(name) for name in _BASE_VOICES}
    adjustments = {name: _load_adjustment(name) for name in _ADJUSTMENTS}
    directory = _OUTPUT_DIRECTORY / "voices"
    shutil.rmtree(directory, ignore_errors=True)
    directory.mkdir()
    for recipe in recipes:
        voice = _mix(recipe, base_voices, adjustments)
        content = b"".join(voice[part].astype("<f4").tobytes() for part in ("timbre", "duration"))
        _write(directory / f"{recipe['id']}.bin", content)


def main() -> None:
    _OUTPUT_DIRECTORY.mkdir(parents=True, exist_ok=True)
    _build_model()
    _build_voices()
    size = sum(path.stat().st_size for path in _OUTPUT_DIRECTORY.rglob("*") if path.is_file())
    print(f"완료: {_OUTPUT_DIRECTORY} ({size / 2**20:.0f}MB)")


if __name__ == "__main__":
    main()
