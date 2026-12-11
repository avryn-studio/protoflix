//go:build android

// Command libpfaway is the apps' way home through the boxes (ADR 0067), as a
// shared library the TV and the phone load (libpfaway.so), called through JNI
// by dev.protoflix.core.away.AwayNative. No gomobile: a few C helpers below
// reach the JNI environment. Build: apps/away/build.sh.
package main

/*
#include <jni.h>
#include <stdlib.h>

static jsize pf_len(JNIEnv *env, jbyteArray a) { return (*env)->GetArrayLength(env, a); }
static void pf_bytes(JNIEnv *env, jbyteArray a, jsize n, void *out) { (*env)->GetByteArrayRegion(env, a, 0, n, (jbyte *)out); }
static jbyteArray pf_new_bytes(JNIEnv *env, void *in, jsize n) {
	jbyteArray a = (*env)->NewByteArray(env, n);
	if (a != NULL) (*env)->SetByteArrayRegion(env, a, 0, n, (const jbyte *)in);
	return a;
}
static const char *pf_chars(JNIEnv *env, jstring s) { return (*env)->GetStringUTFChars(env, s, NULL); }
static void pf_release(JNIEnv *env, jstring s, const char *c) { (*env)->ReleaseStringUTFChars(env, s, c); }
static jstring pf_string(JNIEnv *env, const char *c) { return (*env)->NewStringUTF(env, c); }
*/
import "C"

import (
	"context"
	"encoding/json"
	"net/netip"
	"strings"
	"sync"
	"time"
	"unsafe"

	"protoflix/server/internal/federation/away"
)

var (
	mu     sync.Mutex
	client *away.Client
)

func bytesOf(env *C.JNIEnv, a C.jbyteArray) []byte {
	if a == 0 {
		return nil
	}
	n := C.pf_len(env, a)
	if n <= 0 || n > 4096 {
		return nil
	}
	b := make([]byte, int(n))
	C.pf_bytes(env, a, n, unsafe.Pointer(&b[0]))
	return b
}

func stringOf(env *C.JNIEnv, s C.jstring) string {
	if s == 0 {
		return ""
	}
	c := C.pf_chars(env, s)
	defer C.pf_release(env, s, c)
	return C.GoString(c)
}

func jstring(env *C.JNIEnv, s string) C.jstring {
	c := C.CString(s)
	defer C.free(unsafe.Pointer(c))
	return C.pf_string(env, c)
}

func stateJSON(st away.State) string {
	b, _ := json.Marshal(st)
	return string(b)
}

//export Java_dev_protoflix_core_away_AwayNative_start
func Java_dev_protoflix_core_away_AwayNative_start(env *C.JNIEnv, cls C.jclass, meetAddrs C.jstring, secretHash, serverKey C.jbyteArray) C.jint {
	var addrs []netip.AddrPort
	for _, a := range strings.Split(stringOf(env, meetAddrs), ",") {
		if ap, err := netip.ParseAddrPort(strings.TrimSpace(a)); err == nil {
			addrs = append(addrs, ap)
		}
	}
	c, err := away.Start(away.Config{Meet: addrs, SecretHash: bytesOf(env, secretHash), ServerKey: bytesOf(env, serverKey)})
	if err != nil {
		return -1
	}
	mu.Lock()
	old := client
	client = c
	mu.Unlock()
	if old != nil {
		old.Close()
	}
	return C.jint(c.Port())
}

//export Java_dev_protoflix_core_away_AwayNative_preface
func Java_dev_protoflix_core_away_AwayNative_preface(env *C.JNIEnv, cls C.jclass) C.jbyteArray {
	mu.Lock()
	c := client
	mu.Unlock()
	if c == nil {
		return 0 // cgo gives JNI's references as uintptr
	}
	p := c.Preface()
	return C.pf_new_bytes(env, unsafe.Pointer(&p[0]), C.jsize(len(p)))
}

//export Java_dev_protoflix_core_away_AwayNative_connect
func Java_dev_protoflix_core_away_AwayNative_connect(env *C.JNIEnv, cls C.jclass, timeoutMillis C.jint) C.jstring {
	mu.Lock()
	c := client
	mu.Unlock()
	if c == nil {
		return jstring(env, `{"error":"stopped"}`)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMillis)*time.Millisecond)
	defer cancel()
	_, _ = c.Connect(ctx)
	return jstring(env, stateJSON(c.State()))
}

//export Java_dev_protoflix_core_away_AwayNative_state
func Java_dev_protoflix_core_away_AwayNative_state(env *C.JNIEnv, cls C.jclass) C.jstring {
	mu.Lock()
	c := client
	mu.Unlock()
	if c == nil {
		return jstring(env, `{}`)
	}
	return jstring(env, stateJSON(c.State()))
}

//export Java_dev_protoflix_core_away_AwayNative_stop
func Java_dev_protoflix_core_away_AwayNative_stop(env *C.JNIEnv, cls C.jclass) {
	mu.Lock()
	c := client
	client = nil
	mu.Unlock()
	if c != nil {
		c.Close()
	}
}

func main() {}
