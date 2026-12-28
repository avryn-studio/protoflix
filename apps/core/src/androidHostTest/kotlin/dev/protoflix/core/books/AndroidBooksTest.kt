package dev.protoflix.core.books

import java.io.File
import java.nio.file.Files
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull

class AndroidBooksTest {
    /** The page carried by the app is the server's, letter for letter: its hash is what lets its script run. */
    @Test
    fun the_page_is_the_servers_own() {
        val frame = generateSequence(File("").absoluteFile) { it.parentFile }.map { File(it, "server/internal/books/frame") }.first { it.isDirectory }
        fun text(n: String) = File(frame, n).readText().replace("\r\n", "\n")
        assertEquals(text("epub.js"), FrameSource.JS)
        assertEquals(text("epub.css"), FrameSource.CSS)
        assertEquals(true, text("frame.go").contains("`${FrameSource.BODY}`"))
    }

    @Test
    fun the_disk_keeps_whole_files_inside_its_folder() {
        val root = Files.createTempDirectory("books").toFile()
        val d = AndroidBookDisk(root)
        d.write("a/b", byteArrayOf(1, 2, 3))
        d.begin("a/c").run { write(byteArrayOf(9, 9), 1); drop() }
        assertNull(d.read("a/c"))
        assertEquals(3, d.size("a"))
        assertEquals(listOf("b"), d.list("a"))
        assertFailsWith<IllegalStateException> { d.write("../x", byteArrayOf()) }
        d.delete("a")
        assertEquals(0, d.size("a"))
        root.deleteRecursively()
    }
}
