import java.io.File
import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
    id("org.jetbrains.kotlin.plugin.serialization")
}

android {
    namespace = "dev.protoflix.tv"
    compileSdk = 37

    defaultConfig {
        applicationId = "dev.protoflix.tv"
        minSdk = 26
        targetSdk = 36
        versionCode = 22
        versionName = "1.1.0"
        buildConfigField("String", "COMMIT", "\"${rootProject.extra["buildCommit"]}\"")
    }

    // Only the two ABIs TV chipsets ship: arm64 and the 32-bit userland many still run.
    splits {
        abi {
            isEnable = false
        }
    }

    // The release key lives outside the repository, on the machine that publishes (~/.protoflix/android-tv by default).
    // Without it the release APK stays unsigned, as on the phone: it installs nowhere (audit V1, 1.12).
    val signing = File(System.getenv("PROTOFLIX_TV_SIGNING") ?: "${System.getProperty("user.home")}/.protoflix/android-tv/signing.properties")
    signingConfigs {
        if (signing.isFile) {
            create("release") {
                val p = Properties().apply { signing.inputStream().use { load(it) } }
                storeFile = signing.parentFile.resolve(p.getProperty("storeFile"))
                storePassword = p.getProperty("storePassword")
                keyAlias = p.getProperty("keyAlias")
                keyPassword = p.getProperty("keyPassword")
                // v3 as well as v2: the key can be rotated one day without every TV reinstalling (audit V1, zone 8).
                enableV2Signing = true
                enableV3Signing = true
            }
        }
    }

    buildTypes {
        debug {
            applicationIdSuffix = ".debug"
        }
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            // Never the debug key: Android installs an update only over an app signed alike, so a release signed with it
            // could neither update nor be updated by the TV's own updater.
            signingConfig = signingConfigs.findByName("release")
        }
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    // The way home through the boxes (ADR 0067), once built (apps/away/build.sh): without it, the app reaches its
    // server directly only, and says so.
    sourceSets["main"].jniLibs.srcDir("../away/out/jniLibs")

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    packaging {
        resources.excludes += setOf("/META-INF/{AL2.0,LGPL2.1}", "/META-INF/*.version", "DebugProbesKt.bin", "kotlin-tooling-metadata.json")
        // Android TV runs on ARM: the x86 libraries (5 MB of FFmpeg) only served the emulator, which still plays, the
        // server converting what it cannot decode.
        jniLibs.excludes += setOf("lib/x86/**", "lib/x86_64/**")
        // Compressed in the APK: a TV carries both ARM builds but extracts only its own, so download and storage
        // both shrink (FFmpeg compresses to about half).
        jniLibs.useLegacyPackaging = true
    }

    testOptions {
        unitTests.isReturnDefaultValues = true
    }
}

dependencies {
    // Compose without Material or tv-material: every control is ProtoFlix's own, drawn from the web's tokens.
    implementation(platform("androidx.compose:compose-bom:2026.09.00"))
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.ui:ui-text")
    implementation("androidx.compose.animation:animation")
    implementation("androidx.activity:activity-compose:1.13.0")
    implementation("androidx.profileinstaller:profileinstaller:1.4.1")

    implementation(project(":core"))
    // The audio decoders the TV carries (ADR 0042), once built: DTS and TrueHD where the box and the sound bar have none.
    findProject(":ffmpeg-audio")?.let { implementation(it) }

    implementation("androidx.media3:media3-exoplayer:1.11.1")
    implementation("androidx.media3:media3-exoplayer-hls:1.11.1")
    implementation("androidx.media3:media3-datasource-okhttp:1.11.1")

    implementation("com.squareup.okhttp3:okhttp:5.5.1")
    implementation("org.jetbrains.kotlinx:kotlinx-serialization-json:1.12.0")
    implementation("io.coil-kt.coil3:coil-compose:3.6.3")
    implementation("io.coil-kt.coil3:coil-network-okhttp:3.6.3")
    implementation("com.google.zxing:core:3.5.4")

    debugImplementation("androidx.compose.ui:ui-tooling")

    testImplementation("junit:junit:4.13.2")
}
