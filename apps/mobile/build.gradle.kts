// The phone and tablet app's screens, for Android and iOS (ADR 0033). The platforms bring only what they alone can:
// storage, the HTTP transport, finding servers on the network. :mobile-android is the Android app around it.
plugins {
    id("org.jetbrains.kotlin.multiplatform")
    id("com.android.kotlin.multiplatform.library")
    id("org.jetbrains.compose")
    id("org.jetbrains.kotlin.plugin.compose")
}

kotlin {
    android {
        namespace = "dev.protoflix.mobile"
        compileSdk = 37
        minSdk = 26
        withHostTest {}
        androidResources { enable = true }
    }
    iosArm64()
    iosSimulatorArm64()

    sourceSets {
        commonMain.dependencies {
            api(project(":core"))
            implementation("org.jetbrains.compose.runtime:runtime:1.12.2")
            implementation("org.jetbrains.compose.foundation:foundation:1.12.2")
            implementation("org.jetbrains.compose.ui:ui:1.12.2")
            implementation("org.jetbrains.compose.components:components-resources:1.12.2")
            implementation("io.coil-kt.coil3:coil-compose:3.6.3")
        }
        androidMain.dependencies {
            implementation("androidx.activity:activity-compose:1.13.0")
        }
        commonTest.dependencies {
            implementation(kotlin("test"))
            implementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.11.0")
        }
    }
}

compose.resources {
    packageOfResClass = "dev.protoflix.mobile.res"
}

// iOS does not build on Windows, so nothing else would notice a JVM or Android call in the shared screens.
val portable = tasks.register("checkCommonPortable") {
    val sources = fileTree("src/commonMain/kotlin")
    inputs.files(sources)
    doLast {
        val bad = sources.files.flatMap { f ->
            f.readLines().mapIndexedNotNull { i, line ->
                val t = line.trim()
                if (t.startsWith("import java.") || t.startsWith("import android.") || t.startsWith("import androidx.activity") ||
                    ".format(" in t) "${f.name}:${i + 1}: $t" else null
            }
        }
        check(bad.isEmpty()) { "Not portable to iOS:\n" + bad.joinToString("\n") }
    }
}
tasks.matching { it.name == "compileAndroidMain" }.configureEach { dependsOn(portable) }
