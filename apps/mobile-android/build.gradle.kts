import java.io.File
import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
}

android {
    namespace = "dev.protoflix.mobile.android"
    compileSdk = 37

    defaultConfig {
        applicationId = "dev.protoflix.mobile"
        minSdk = 26
        targetSdk = 36
        versionCode = 20
        versionName = "1.1.0"
        buildConfigField("String", "COMMIT", "\"${rootProject.extra["buildCommit"]}\"")
    }

    // The release key lives outside the repository, like the TV's (~/.protoflix/mobile by default).
    val signing = File(System.getenv("PROTOFLIX_MOBILE_SIGNING") ?: "${System.getProperty("user.home")}/.protoflix/mobile/signing.properties")
    signingConfigs {
        if (signing.isFile) {
            create("release") {
                val p = Properties().apply { signing.inputStream().use { load(it) } }
                storeFile = signing.parentFile.resolve(p.getProperty("storeFile"))
                storePassword = p.getProperty("storePassword")
                keyAlias = p.getProperty("keyAlias")
                keyPassword = p.getProperty("keyPassword")
                // v3 as well (audit V1, zone 8): it alone lets the key be rotated one day without reinstalling.
                enableV3Signing = true
            }
        }
    }

    // Push (ADR 0034): the Firebase project's values for each app id, read from google-services.json outside the
    // repository (~/.protoflix/push by default), and the project's relay. Without the file the app has no push and
    // keeps its periodic check. -Pprotoflix.pushRelay=... points a build at another relay (a local one for tests).
    val pushDir = File(System.getenv("PROTOFLIX_PUSH_DIR") ?: "${System.getProperty("user.home")}/.protoflix/push")
    val firebase = pushDir.resolve("google-services.json").takeIf { it.isFile }?.let { groovy.json.JsonSlurper().parse(it) as Map<*, *> }
    val pushRelay = (findProperty("protoflix.pushRelay") as String?) ?: "https://push.protoflix.club"
    fun com.android.build.api.dsl.ApplicationBuildType.push(appId: String) {
        val project = firebase?.get("project_info") as Map<*, *>?
        val client = (firebase?.get("client") as List<*>?)?.map { it as Map<*, *> }?.firstOrNull {
            ((it["client_info"] as Map<*, *>)["android_client_info"] as Map<*, *>)["package_name"] == appId
        }
        val appIdValue = (client?.get("client_info") as Map<*, *>?)?.get("mobilesdk_app_id") as String?
        val apiKey = ((client?.get("api_key") as List<*>?)?.firstOrNull() as Map<*, *>?)?.get("current_key") as String?
        val ok = project != null && appIdValue != null && apiKey != null
        fun field(name: String, value: String?) = buildConfigField("String", name, "\"" + (if (ok) value.orEmpty() else "") + "\"")
        field("FCM_APP_ID", appIdValue)
        field("FCM_API_KEY", apiKey)
        field("FCM_PROJECT_ID", project?.get("project_id") as String?)
        field("FCM_SENDER_ID", project?.get("project_number") as String?)
        field("PUSH_RELAY", pushRelay)
    }

    buildTypes {
        debug {
            applicationIdSuffix = ".debug"
            push("dev.protoflix.mobile.debug")
        }
        release {
            push("dev.protoflix.mobile")
            // Phones only: the x86_64 libraries (about 5 MB of FFmpeg) serve the emulator, which runs the debug build
            // (security audit V1, zone 13). armeabi-v7a stays for the 32-bit phones.
            ndk { abiFilters += listOf("arm64-v8a", "armeabi-v7a") }
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            // Never the debug key: Android installs an update only over an app signed alike, so a release signed with
            // it could neither update nor be updated. Without the release key, the release APK stays unsigned: it installs nowhere.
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
    }

    testOptions {
        unitTests.isReturnDefaultValues = true
    }
}

dependencies {
    testImplementation("junit:junit:4.13.2")
    implementation(project(":mobile"))
    implementation("androidx.activity:activity-compose:1.13.0")
    implementation("androidx.profileinstaller:profileinstaller:1.4.1")
    implementation("io.coil-kt.coil3:coil:3.6.3")
    implementation("io.coil-kt.coil3:coil-network-okhttp:3.6.3")
    // Music in the background: the notification, the lock screen and the headphones drive it (Media3, as the player).
    implementation("androidx.media3:media3-session:1.11.1")
    // The app's own audio decoders (ADR 0042), once built (apps/ffmpeg-audio/build.sh).
    findProject(":ffmpeg-audio")?.let { implementation(it) }
    implementation("androidx.media3:media3-datasource-okhttp:1.11.1") // already in the app through core
    // Signing in by the web's QR code: Google's scanner, run by Play services. No camera permission, no viewfinder to
    // keep, downloaded on first use; a phone without Play services signs in by password or code.
    implementation("com.google.android.gms:play-services-code-scanner:16.1.0")
    // The invitation's QR code, drawn on the phone (ADR 0040): the encoder the TV already carries for its sign-in code.
    implementation("com.google.zxing:core:3.5.4")
    // Instant notifications (ADR 0034): FCM is reached only through Google's library, on phones with Play services.
    // The app's notifications are encrypted for it by its server; the relay and Google see ciphertext.
    implementation("com.google.firebase:firebase-messaging:26.0.1")
    constraints {
        // The scanner brings fragment 1.0, too old for the activity results the app asks with (notifications):
        // release lint refuses it. Not a new dependency, the same one at a current version.
        implementation("androidx.fragment:fragment:1.8.9")
        // Compose brings graphics-path 1.0.1, whose native library is not aligned on 16 KB pages, as Android 15+
        // phones in 16 KB mode require: the same library at the version that is.
        implementation("androidx.graphics:graphics-path:1.1.0")
    }
}
