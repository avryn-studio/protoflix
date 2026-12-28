// What the TV and the mobile app share (ADR 0033): the API's shapes and client, module surfaces, track choice, WebVTT.
// No Android or Compose here: the apps keep their own state and screens.
plugins {
    id("org.jetbrains.kotlin.multiplatform")
    id("com.android.kotlin.multiplatform.library")
    id("org.jetbrains.kotlin.plugin.serialization")
}

// The page a chapter is shown in is the server's own (server/internal/books/frame): one source, carried by the apps so
// that a book opens without a network and no script comes from the server.
abstract class BookFrame : DefaultTask() {
    @get:InputFiles @get:PathSensitive(PathSensitivity.NAME_ONLY) abstract val files: ConfigurableFileCollection
    @get:OutputDirectory abstract val out: DirectoryProperty

    @TaskAction
    fun write() {
        fun text(name: String) = files.first { it.name == name }.readText().replace("\r\n", "\n")
        val body = Regex("page\\(strings.ReplaceAll\\(epubJS[^`]*`([^`]+)`").find(text("frame.go"))?.groupValues?.get(1) ?: error("frame.go: no body found for the EPUB page")
        // In pieces: a constant holds 64 kB at most.
        fun literal(s: String) = s.chunked(16_000).joinToString(" +\n        ") { part ->
            "\"" + part.replace("\\", "\\\\").replace("\"", "\\\"").replace("$", "\\$").replace("\n", "\\n").replace("\t", "\\t") + "\""
        }
        val to = out.get().file("dev/protoflix/core/books/FrameSource.kt").asFile
        to.parentFile.mkdirs()
        to.writeText("""// Written by the build from server/internal/books/frame.
package dev.protoflix.core.books

object FrameSource {
    const val BODY = ${literal(body)}
    val CSS: String = listOf(${literal(text("epub.css")).replace(" +\n", ",\n")}).joinToString("")
    val JS: String = listOf(${literal(text("epub.js")).replace(" +\n", ",\n")}).joinToString("")
}
""")
    }
}

val bookFrame = tasks.register<BookFrame>("bookFrame") {
    val dir = rootDir.resolve("../server/internal/books/frame")
    files.from(dir.resolve("epub.js"), dir.resolve("epub.css"), dir.resolve("frame.go"))
    out = layout.buildDirectory.dir("generated/bookFrame")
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
        commonMain { kotlin.srcDir(bookFrame) }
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
