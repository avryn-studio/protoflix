package dev.protoflix.mobile

import dev.protoflix.core.backup.BackupPlan
import dev.protoflix.core.backup.BackupStatus
import dev.protoflix.core.backup.DeviceAlbum
import kotlinx.coroutines.flow.StateFlow

/** What the person lets the app see of the phone's photos. [SOME]: only those they picked in the system's own window. */
enum class PhotoAccess { NONE, SOME, ALL }

/**
 * The backup of the phone's photos to the signed-in account's own space: what the platform does of it (reading the
 * photos, working while the app is closed). The rules are in core ([dev.protoflix.core.backup.PhotoBackup]).
 */
interface PhotoBackups {
    /** Where it stands, for the signed-in account. */
    val status: StateFlow<BackupStatus>

    /** The signed-in account's choices; changing them stops what runs and starts again under the new ones. */
    var plan: BackupPlan

    fun access(): PhotoAccess

    /** Opens the system's question, and gives what the person answered. */
    suspend fun askAccess(): PhotoAccess

    /** The app's page in the phone's settings: the only way back after a lasting refusal. */
    fun openSettings()

    suspend fun albums(): List<DeviceAlbum>

    /** Copies what is new without waiting for the next look. */
    fun runNow()

    /** The person wants Wi-Fi only, and the phone is not on it. */
    fun waitsForWifi(): Boolean

    /** Seconds since 1970, by the phone's clock: what comes from now on is new. */
    fun nowSeconds(): Long
}
