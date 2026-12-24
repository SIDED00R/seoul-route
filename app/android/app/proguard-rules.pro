# 카카오 지도 SDK 와 ONNX Runtime 의 네이티브 코드가 자바 클래스를 이름으로 찾는다. 이름이 바뀌거나 지워지면 release
# 빌드에서만 죽는다.
-keep class com.kakao.vectormap.** { *; }
-keep interface com.kakao.vectormap.**
-keep class ai.onnxruntime.** { *; }
