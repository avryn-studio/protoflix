package dev.protoflix.tv.data

import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalContext
import dev.protoflix.core.discovery.FoundServer
import dev.protoflix.core.discovery.ServerSearch

/*
 * Servers announcing themselves on the local network, for as long as the composition lasts. Nothing
 * found is no error: the address can still be typed, which remote servers always need anyway.
 */
@Composable
fun rememberFoundServers(): List<FoundServer> {
    val context = LocalContext.current
    val found = remember { mutableStateListOf<FoundServer>() }
    DisposableEffect(Unit) {
        val search = ServerSearch(context) { server ->
            if (found.none { it.url == server.url }) found.add(server)
        }
        search.start()
        onDispose { search.stop() }
    }
    return found
}
