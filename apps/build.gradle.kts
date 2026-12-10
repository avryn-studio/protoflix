plugins {
    id("com.android.application") version "9.5.1" apply false
    id("com.android.library") version "9.5.1" apply false
    id("com.android.kotlin.multiplatform.library") version "9.5.1" apply false
    id("org.jetbrains.kotlin.multiplatform") version "2.4.21" apply false
    id("org.jetbrains.kotlin.plugin.compose") version "2.4.21" apply false
    id("org.jetbrains.compose") version "1.12.2" apply false
    id("org.jetbrains.kotlin.plugin.serialization") version "2.4.21" apply false
}

// The commit an APK is built from, put in its BuildConfig.COMMIT (security audit V1, 8.3): a published APK can be
// traced back to its source. "-dirty" when tracked files differ from it; -Pprotoflix.commit=... outside a git checkout.
val buildCommit by extra(
    providers.gradleProperty("protoflix.commit").orNull ?: run {
        fun git(vararg args: String) = providers.exec {
            commandLine("git", *args)
            isIgnoreExitValue = true
        }.standardOutput.asText.get().trim()
        val head = git("rev-parse", "HEAD")
        when {
            head.isEmpty() -> "unknown"
            git("status", "--porcelain", "--untracked-files=no").isNotEmpty() -> "$head-dirty"
            else -> head
        }
    },
)
