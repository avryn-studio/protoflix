pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        mavenCentral()
    }
}

rootProject.name = "protoflix-apps"
include(":core", ":tv", ":mobile", ":mobile-android", ":wear")

// The audio decoders the apps carry (ADR 0042), once ffmpeg-audio/build.sh has made them; -Pprotoflix.ffmpegAudio=false
// builds without them. A release must have them: deploy/package checks it.
if (providers.gradleProperty("protoflix.ffmpegAudio").orNull != "false" && file("ffmpeg-audio/out/jniLibs").isDirectory) {
    include(":ffmpeg-audio")
}
