package dev.protoflix.core.playback

import android.app.ActivityManager
import android.content.Context

/**
 * What the player's buffer and the picture cache may take, from what Android gives this app (audit V1, zone 13).
 * ExoPlayer keeps its buffer in Java arrays, so it counts against the heap limit (memoryClass), not the set's RAM:
 * a 1 GB TV often gives 96 to 128 MB, which a fixed 96 MB buffer during a 4K remux would nearly fill.
 */
object MemoryBudget {
    private const val MB = 1024 * 1024

    /** The heap this app may grow to, in bytes, and whether Android calls the device low on memory. */
    private fun heap(context: Context): Pair<Long, Boolean> {
        val am = context.getSystemService(Context.ACTIVITY_SERVICE) as ActivityManager
        return am.memoryClass.toLong() * MB to am.isLowRamDevice
    }

    /** The player's buffer in bytes: 96 MB at most, 40 % of the heap, 48 MB on a device Android calls low on memory. */
    fun playerBufferBytes(context: Context): Int {
        val (heap, low) = heap(context)
        val cap = if (low) 48L * MB else 96L * MB
        return minOf(cap, heap * 4 / 10).toInt()
    }

    /** The decoded pictures kept in memory, in bytes: 56 MB at most, 15 % of the heap, 24 MB on a low-memory device. */
    fun imageCacheBytes(context: Context): Long {
        val (heap, low) = heap(context)
        val cap = if (low) 24L * MB else 56L * MB
        return minOf(cap, heap * 15 / 100)
    }
}
