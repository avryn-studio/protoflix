// What the TV and the mobile app share (ADR 0033): the API's shapes and client, module surfaces, track choice, WebVTT.
// No Android or Compose here: the apps keep their own state and screens.
plugins {
    id("org.jetbrains.kotlin.multiplatform")
    id("com.android.kotlin.multiplatform.library")
    id("org.jetbrains.kotlin.plugin.serialization")
}

kotlin {
    android {
        namespace = "dev.protoflix.core"
        compileSdk = 37
        minSdk = 26
        withHostTest {}
    }
    iosArm64()
    iosSimulatorArm64()
    // iOS only builds on a Mac. On Windows, this native target compiles and runs the common code and its tests
    // against the Kotlin/Native library, so a java.* call cannot slip into code that iOS will need.
    mingwX64()

    sourceSets {
        commonMain.dependencies {
            implementation("org.jetbrains.kotlinx:kotlinx-coroutines-core:1.11.0")
            api("org.jetbrains.kotlinx:kotlinx-serialization-json:1.12.0")
        }
        commonTest.dependencies {
            implementation(kotlin("test"))
            implementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.11.0")
        }
        androidMain.dependencies {
            api("com.squareup.okhttp3:okhttp:5.5.1")
            // The player both apps play through on Android (Media3Player), and what DeviceCaps asks of it.
            api("androidx.media3:media3-exoplayer:1.11.1")
            implementation("androidx.media3:media3-exoplayer-hls:1.11.1")
            implementation("androidx.media3:media3-datasource-okhttp:1.11.1")
        }
    }
}
