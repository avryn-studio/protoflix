package dev.protoflix.mobile.ui

actual fun zoneOffsetMs(epochMs: Long): Long = java.util.TimeZone.getDefault().getOffset(epochMs).toLong()
