package dev.protoflix.core.books

import java.io.File
import java.io.FileOutputStream

/** The books' folder, inside the app's own storage and out of the system's backups ([root]). */
class AndroidBookDisk(private val root: File) : BookDisk {
    private fun file(path: String): File {
        val f = File(root, path)
        check(f.canonicalPath.startsWith(root.canonicalPath + File.separator)) { "outside the books" }
        return f
    }

    override fun read(path: String): ByteArray? = file(path).takeIf { it.isFile }?.readBytes()

    override fun write(path: String, bytes: ByteArray) = begin(path).run {
        try {
            write(bytes, bytes.size)
            done()
        } catch (e: Exception) {
            drop()
            throw e
        }
    }

    override fun begin(path: String): BookWriter {
        val to = file(path)
        to.parentFile?.mkdirs()
        // Two at once never write into one another.
        val part = File.createTempFile("part", null, to.parentFile)
        val out = FileOutputStream(part)
        return object : BookWriter {
            override fun write(bytes: ByteArray, count: Int) = out.write(bytes, 0, count)
            override fun done() {
                out.close()
                if (!part.renameTo(to)) {
                    part.delete()
                    throw java.io.IOException("could not keep $path")
                }
            }
            override fun drop() {
                runCatching { out.close() }
                part.delete()
            }
        }
    }

    override fun size(path: String): Long = file(path).walkTopDown().filter { it.isFile }.sumOf { it.length() }
    override fun delete(path: String) { file(path).deleteRecursively() }
    override fun list(path: String): List<String> = file(path).listFiles().orEmpty().filter { it.isFile }.sortedBy { it.lastModified() }.map { it.name }
    override fun touch(path: String) { file(path).setLastModified(System.currentTimeMillis()) }
    override fun local(path: String): String = file(path).path
}
