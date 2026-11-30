package dev.protoflix.core.api

import android.content.Context
import java.io.File
import kotlinx.serialization.Serializable

/*
 * An app's crash, kept on the device and handed to its server at the next start (ADR 0053 § 5): the admin finds it
 * with the server's errors, under app.tv or app.mobile. A crash cannot be sent when it happens (the process is
 * ending), so it is written to a small file first, then sent once signed in, then the file goes.
 */
object CrashNote {
    private const val FILE = "crash-note.json"

    @Serializable
    private data class Note(
        val client: String,
        val version: String,
        val kind: String,
        val message: String,
        val where: String,
        val stack: String,
        /** Where the code failed: "PlayerScreen.kt:812", the file and line of the app's first frame. */
        val frame: String = "",
    )

    /** Notes the crashes of this process, then lets the system's own handler end it as before. */
    fun install(context: Context, client: String, version: String) {
        val app = context.applicationContext
        val previous = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { thread, e ->
            runCatching { write(app, client, version, e) }
            previous?.uncaughtException(thread, e)
        }
    }

    private fun write(context: Context, client: String, version: String, e: Throwable) {
        val root = generateSequence(e) { it.cause }.last()
        val note = Note(
            client = client,
            version = version.take(40),
            kind = (root::class.java.name).takeIf { KIND.matches(it) } ?: "Throwable",
            message = (root.message ?: "").take(500),
            where = where(root),
            stack = e.stackTraceToString().take(8 * 1024),
            frame = frame(root),
        )
        File(context.filesDir, FILE).writeText(Wire.encodeToString(Note.serializer(), note))
    }

    /** The app's first frame: where the code was, by class and method, never a value. */
    private fun where(e: Throwable): String {
        val frame = e.stackTrace.firstOrNull { it.className.startsWith("dev.protoflix.") } ?: e.stackTrace.firstOrNull()
            ?: return ""
        return "${frame.className.substringAfterLast('.')}.${frame.methodName}".filter { it.isLetterOrDigit() || it in "._-" }.take(120)
    }

    /** The file and line of the app's first frame (or the first frame), as the server accepts them. */
    private fun frame(e: Throwable): String {
        val f = e.stackTrace.firstOrNull { it.className.startsWith("dev.protoflix.") } ?: e.stackTrace.firstOrNull() ?: return ""
        val file = f.fileName ?: return ""
        return if (FRAME.matches(file) && f.lineNumber > 0) "$file:${f.lineNumber}" else ""
    }

    /** Sends the crash the last run left, if any; kept for the next start when the server cannot take it. */
    suspend fun sendPending(context: Context, api: Api) {
        val file = File(context.applicationContext.filesDir, FILE)
        if (!file.exists()) return
        val note = runCatching { Wire.decodeFromString(Note.serializer(), file.readText()) }.getOrNull()
        if (note == null) {
            file.delete()
            return
        }
        runCatching {
            api.reportClientError(note.client, note.version, note.kind, note.message, note.where, note.stack, fatal = true, frame = note.frame)
        }.onSuccess { file.delete() }
            .onFailure { e -> if (e is ApiError && e.status in 400..499 && e.status != 401 && e.status != 429) file.delete() }
    }

    private val KIND = Regex("^[A-Za-z_][A-Za-z0-9_.$]{0,80}$")
    private val FRAME = Regex("""^[A-Za-z0-9_$]{1,80}\.(kt|java)$""")
}
