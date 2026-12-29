plugins {
    id("com.android.application")
    id("dev.flutter.flutter-gradle-plugin")
}

android {
    // 패키지(namespace)만 Kotlin 규칙대로 붙여 쓴다. applicationId 는 설치된 앱의 식별자라 그대로 둔다.
    namespace = "kr.seoulroute.seoulroute"
    compileSdk = flutter.compileSdkVersion
    ndkVersion = flutter.ndkVersion

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    defaultConfig {
        applicationId = "kr.seoulroute.seoul_route"
        minSdk = flutter.minSdkVersion
        targetSdk = flutter.targetSdkVersion
        versionCode = flutter.versionCode
        versionName = flutter.versionName
    }

    // 개발계·운영 분리. dev 는 패키지 뒤에 .dev 가 붙어 운영 앱과 한 폰에 같이 설치되고, 이름에 Dev 가 붙는다.
    // Google 로그인은 flavor 마다 Google Cloud 콘솔 Android 클라이언트(패키지명 + 서명 SHA-1)가 따로 필요하다.
    // flutter run/build 에 --flavor dev 또는 --flavor prod 를 반드시 준다.
    buildFeatures {
        resValues = true // AGP 9 는 기본 꺼짐. flavor 별 app_name 을 만든다
    }
    flavorDimensions += "environment"
    productFlavors {
        create("dev") {
            dimension = "environment"
            applicationIdSuffix = ".dev"
            resValue("string", "app_name", "서울 길찾기 Dev")
        }
        create("prod") {
            dimension = "environment"
            resValue("string", "app_name", "서울 길찾기")
        }
    }

    androidResources {
        noCompress += "onnx" // 음성 모델을 APK 에서 바로 메모리로 읽는다(SpeechSynthesizer)
    }

    buildTypes {
        release {
            // 로컬 release 실행용이며 배포 전 별도 서명이 필요하다.
            signingConfig = signingConfigs.getByName("debug")
        }
    }
}

androidComponents {
    // 운영 앱은 arm64 폰에만 설치한다. Flutter 가 defaultConfig 의 abiFilters 를 세 ABI 로 채우고 flavor 값은 거기에
    // 더해지기만 해서, 나머지 ABI 는 패키징에서 뺀다. dev 는 x86_64 에뮬레이터에서 쓴다.
    onVariants(selector().withFlavor("environment" to "prod")) { variant ->
        variant.packaging.jniLibs.excludes.addAll("lib/armeabi-v7a/**", "lib/x86_64/**")
    }
}

kotlin {
    compilerOptions {
        jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17
    }
}

flutter {
    source = "../.."
}

dependencies {
    // 1.29.0 부터는 앱이 켜질 때 Microsoft 로 사용 정보를 보내는 기능(TelemetryInitializer)이 들어 있다. 올리지 않는다.
    implementation("com.microsoft.onnxruntime:onnxruntime-android:1.28.0")
}
