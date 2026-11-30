package dev.protoflix.mobile.screens

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

// The typed address (HTTPS first, then HTTP) is tested in core: AddressesTest.

class SignInCodeTest {
    @Test
    fun theWebsQrCodeIsRead() {
        val code = parseSignInCode("protoflix://signin?server=http%3A%2F%2F192.168.1.20%3A8096&token=a-b_c")
        assertEquals(SignInCode("http://192.168.1.20:8096", "a-b_c"), code)
        assertEquals("é d", percentDecode("%C3%A9%20d"))
    }

    @Test
    fun otherCodesAreNot() {
        assertNull(parseSignInCode("https://example.com"))
        assertNull(parseSignInCode("protoflix://signin?server=http%3A%2F%2Fbox&token="))
        assertNull(parseSignInCode("protoflix://signin?server=ftp%3A%2F%2Fbox&token=x"))
        assertNull(parseSignInCode("protoflix://signin?server=%ZZ&token=x"))
        assertNull(parseSignInCode("protoflix://signin?token=x"))
    }
}
