// Media3's FFmpeg extension for audio, and ProtoFlix's FFmpeg video decoder in its place (ADR 0042): their Java part,
// libffmpegJNI.so and the licences shown by the apps, all made by build.sh into out/ from ProtoFlix's FFmpeg. In both apps once
// out/ is built.
plugins {
    id("com.android.library")
}

android {
    namespace = "androidx.media3.decoder.ffmpeg"
    compileSdk = 37
    defaultConfig {
        minSdk = 26
        // The library's own native methods are found by name: kept as they are in an optimised app.
        consumerProguardFiles("proguard-rules.txt")
    }
    sourceSets["main"].java.srcDir("out/java")
    // The sound (audit V1, zone 12) and the pictures (idea 5 of docs/mobile/idees.md) decoded in isolated processes:
    // ProtoFlix's, kept in git beside build.sh.
    sourceSets["main"].java.srcDir("isolated/java")
    sourceSets["main"].manifest.srcFile("isolated/AndroidManifest.xml")
    sourceSets["main"].jniLibs.srcDir("out/jniLibs")
    sourceSets["main"].assets.srcDir("out/assets")
    sourceSets["test"].java.srcDir("isolated/test")
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

dependencies {
    implementation("androidx.media3:media3-exoplayer:1.11.1")
    implementation("androidx.media3:media3-decoder:1.11.1")
    compileOnly("org.checkerframework:checker-qual:3.43.0")
    compileOnly("androidx.annotation:annotation:1.9.1")
    testImplementation("junit:junit:4.13.2")
}
