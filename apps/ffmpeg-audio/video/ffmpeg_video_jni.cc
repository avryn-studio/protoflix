// ProtoFlix's FFmpeg video decoder for the phone app (ADR 0042): what Media3 1.11 leaves as a stub
// (ExperimentalFfmpegVideoRenderer). FFmpeg decodes; each picture is copied, 8 bits per sample, into the
// output buffer Media3 hands over (initForYuvFrame), then into the Surface as YV12, as Media3's VP9 decoder does.
// Built into libffmpegJNI.so beside Media3's audio code (apps/ffmpeg-audio/build.sh), against the same static FFmpeg.

#include <android/log.h>
#include <android/native_window.h>
#include <android/native_window_jni.h>
#include <dlfcn.h>
#include <jni.h>
#include <stdint.h>
#include <string.h>

extern "C" {
#include "libavcodec/avcodec.h"
#include "libavutil/error.h"
#include "libavutil/imgutils.h"
#include "libavutil/pixdesc.h"
}

#define LOG_TAG "ffmpeg_video_jni"
#define LOGE(...) ((void)__android_log_print(ANDROID_LOG_ERROR, LOG_TAG, __VA_ARGS__))

#define VIDEO_FUNC(RETURN_TYPE, NAME, ...)                                        \
  extern "C" JNIEXPORT RETURN_TYPE                                                \
      Java_androidx_media3_decoder_ffmpeg_FfmpegVideoDecoder_##NAME(JNIEnv* env, \
                                                                    jobject thiz, ##__VA_ARGS__)
#define VIDEO_STATIC_FUNC(RETURN_TYPE, NAME, ...)                                 \
  extern "C" JNIEXPORT RETURN_TYPE                                                \
      Java_androidx_media3_decoder_ffmpeg_FfmpegVideoDecoder_##NAME(JNIEnv* env, \
                                                                    jclass clazz, ##__VA_ARGS__)

namespace {

// What nativeDecode and nativeGetFrame return: they match FfmpegVideoDecoder's constants.
const int kOk = 0;
const int kNoFrame = 1;
const int kError = -1;
// A damaged packet: the stream goes on without it, as every player does.
const int kDamaged = -2;

// Matches VideoDecoderOutputBuffer.COLORSPACE_*.
const int kColorspaceBt601 = 1;
const int kColorspaceBt709 = 2;
const int kColorspaceBt2020 = 3;

// ANativeWindow's YV12: Y, then Cr, then Cb.
const int kImageFormatYV12 = 0x32315659;

// Pictures FFmpeg has given back but Media3 has not taken yet: one packet seldom gives two.
const int kQueue = 8;

typedef int32_t (*SetDataSpace)(ANativeWindow*, int32_t);

struct Context {
  AVCodecContext* codec = nullptr;
  AVPacket* packet = nullptr;
  AVFrame* queue[kQueue] = {};
  int head = 0;
  int count = 0;
  // The Surface's window, touched only by the rendering thread (and close).
  ANativeWindow* window = nullptr;
  int window_width = 0;
  int window_height = 0;
  int window_space = -1;
};

jfieldID data_field;
jfieldID width_field;
jfieldID height_field;
jfieldID y_stride_field;
jfieldID uv_stride_field;
jfieldID colorspace_field;
jfieldID private_field;
jfieldID time_field;
jmethodID init_for_yuv_frame;
SetDataSpace set_data_space;

// A field of the output buffer, or null with the exception cleared: no JNI call is made with one pending.
jfieldID Field(JNIEnv* env, jclass c, const char* name, const char* sig) {
  jfieldID f = env->GetFieldID(c, name, sig);
  if (env->ExceptionCheck()) {
    env->ExceptionClear();
    return nullptr;
  }
  return f;
}

bool LoadIds(JNIEnv* env, jobject output) {
  if (init_for_yuv_frame) return true;
  jclass c = env->GetObjectClass(output);
  if (!c) return false;
  data_field = Field(env, c, "data", "Ljava/nio/ByteBuffer;");
  width_field = Field(env, c, "width", "I");
  height_field = Field(env, c, "height", "I");
  y_stride_field = Field(env, c, "yStride", "I");
  uv_stride_field = Field(env, c, "uvStride", "I");
  colorspace_field = Field(env, c, "colorspace", "I");
  // Free for the decoder's use: 1 when the picture is full range (JPEG levels).
  private_field = Field(env, c, "decoderPrivate", "J");
  // Declared by Buffer's subclass DecoderOutputBuffer; GetFieldID looks up the superclasses.
  time_field = Field(env, c, "timeUs", "J");
  jmethodID m = env->GetMethodID(c, "initForYuvFrame", "(IIIII)Z");
  if (env->ExceptionCheck()) {
    env->ExceptionClear();
    m = nullptr;
  }
  env->DeleteLocalRef(c);
  if (!data_field || !width_field || !height_field || !y_stride_field || !uv_stride_field || !colorspace_field ||
      !private_field || !time_field || !m) {
    return false;
  }
  // ANativeWindow_setBuffersDataSpace is API 28; the app runs from API 26.
  void* lib = dlopen("libandroid.so", RTLD_NOW);
  if (lib) set_data_space = reinterpret_cast<SetDataSpace>(dlsym(lib, "ANativeWindow_setBuffersDataSpace"));
  init_for_yuv_frame = m;
  return true;
}

void ClearQueue(Context* ctx) {
  while (ctx->count > 0) {
    av_frame_free(&ctx->queue[ctx->head]);
    ctx->head = (ctx->head + 1) % kQueue;
    ctx->count--;
  }
  ctx->head = 0;
}

// Takes every picture FFmpeg has ready. kOk, or kError.
int Drain(Context* ctx) {
  for (;;) {
    AVFrame* frame = av_frame_alloc();
    if (!frame) return kError;
    int r = avcodec_receive_frame(ctx->codec, frame);
    if (r == AVERROR(EAGAIN) || r == AVERROR_EOF) {
      av_frame_free(&frame);
      return kOk;
    }
    if (r < 0) {
      av_frame_free(&frame);
      // A picture that could not be finished: the next ones may be fine.
      if (r == AVERROR_INVALIDDATA) continue;
      return kError;
    }
    if (ctx->count == kQueue) {
      // Never seen: drop the oldest rather than grow.
      av_frame_free(&ctx->queue[ctx->head]);
      ctx->head = (ctx->head + 1) % kQueue;
      ctx->count--;
    }
    ctx->queue[(ctx->head + ctx->count) % kQueue] = frame;
    ctx->count++;
  }
}

int Colorspace(const AVFrame* f) {
  switch (f->colorspace) {
    case AVCOL_SPC_BT709:
      return kColorspaceBt709;
    case AVCOL_SPC_BT2020_NCL:
    case AVCOL_SPC_BT2020_CL:
      return kColorspaceBt2020;
    case AVCOL_SPC_BT470BG:
    case AVCOL_SPC_SMPTE170M:
      return kColorspaceBt601;
    default:
      // Unsaid: what the size suggests, as players do.
      return f->height > 576 ? kColorspaceBt709 : kColorspaceBt601;
  }
}

// One plane, 8 bits per sample, into dst: samples above 8 bits are rounded down by [shift] bits (1 for 9 bits, 2 for
// 10). vstep 2 keeps one chroma row in two (4:2:2 to 4:2:0). The inner loop has no branch: the compiler vectorises it.
void CopyPlane(const AVFrame* f, int plane, int width, int rows, int vstep, int shift, uint8_t* dst, int dst_stride) {
  const int round = shift > 0 ? 1 << (shift - 1) : 0;
  for (int y = 0; y < rows; y++) {
    const uint8_t* src = f->data[plane] + (size_t)y * vstep * f->linesize[plane];
    if (shift > 0) {
      const uint16_t* s = reinterpret_cast<const uint16_t*>(src);
      for (int x = 0; x < width; x++) {
        unsigned v = (unsigned)(s[x] + round) >> shift;
        dst[x] = (uint8_t)(v < 255u ? v : 255u);
      }
    } else {
      memcpy(dst, src, width);
    }
    dst += dst_stride;
  }
}

}  // namespace

VIDEO_STATIC_FUNC(jboolean, nativeHasDecoder, jstring jname) {
  const char* name = env->GetStringUTFChars(jname, nullptr);
  bool found = avcodec_find_decoder_by_name(name) != nullptr;
  env->ReleaseStringUTFChars(jname, name);
  return found;
}

VIDEO_FUNC(jlong, nativeInit, jstring jname, jbyteArray extra, jint threads) {
  const char* name = env->GetStringUTFChars(jname, nullptr);
  const AVCodec* codec = avcodec_find_decoder_by_name(name);
  env->ReleaseStringUTFChars(jname, name);
  if (!codec) return 0;
  Context* ctx = new Context();
  ctx->codec = avcodec_alloc_context3(codec);
  ctx->packet = av_packet_alloc();
  if (!ctx->codec || !ctx->packet) goto fail;
  if (extra) {
    jsize size = env->GetArrayLength(extra);
    if (size > 0) {
      ctx->codec->extradata = static_cast<uint8_t*>(av_mallocz(size + AV_INPUT_BUFFER_PADDING_SIZE));
      if (!ctx->codec->extradata) goto fail;
      env->GetByteArrayRegion(extra, 0, size, reinterpret_cast<jbyte*>(ctx->codec->extradata));
      ctx->codec->extradata_size = size;
    }
  }
  // Times in microseconds, as Media3 gives them: a picture keeps its packet's time through reordering.
  ctx->codec->pkt_timebase = AVRational{1, 1000000};
  // The renderer takes up to 1080p (ExperimentalFfmpegVideoRenderer): a stream that claims more is refused by the
  // decoder itself rather than allocated (security audit V1, zone 12).
  ctx->codec->max_pixels = 1920 * 1088;
  ctx->codec->thread_count = threads;
  ctx->codec->thread_type = FF_THREAD_FRAME | FF_THREAD_SLICE;
  if (avcodec_open2(ctx->codec, codec, nullptr) < 0) goto fail;
  return reinterpret_cast<jlong>(ctx);
fail:
  avcodec_free_context(&ctx->codec);
  av_packet_free(&ctx->packet);
  delete ctx;
  return 0;
}

VIDEO_FUNC(void, nativeFlush, jlong handle) {
  Context* ctx = reinterpret_cast<Context*>(handle);
  ClearQueue(ctx);
  avcodec_flush_buffers(ctx->codec);
}

VIDEO_FUNC(jint, nativeDecode, jlong handle, jobject data, jint size, jlong time_us) {
  Context* ctx = reinterpret_cast<Context*>(handle);
  uint8_t* bytes = static_cast<uint8_t*>(env->GetDirectBufferAddress(data));
  if (!bytes) return kError;
  AVPacket* p = ctx->packet;
  p->data = bytes;
  p->size = size;
  p->pts = time_us;
  p->dts = AV_NOPTS_VALUE;
  int r;
  // FFmpeg takes a packet only once it has room: what it holds goes to the queue first.
  while ((r = avcodec_send_packet(ctx->codec, p)) == AVERROR(EAGAIN)) {
    if (Drain(ctx) != kOk) return kError;
    if (ctx->count == kQueue) return kError;
  }
  av_packet_unref(p);
  if (r == AVERROR_INVALIDDATA) return kDamaged;
  if (r < 0) return kError;
  return Drain(ctx);
}

// The oldest picture into the output buffer: kOk, kNoFrame while FFmpeg fills its pipeline, kError.
VIDEO_FUNC(jint, nativeGetFrame, jlong handle, jobject output) {
  Context* ctx = reinterpret_cast<Context*>(handle);
  if (ctx->count == 0) return kNoFrame;
  if (!LoadIds(env, output)) return kError;
  AVFrame* f = ctx->queue[ctx->head];
  ctx->queue[ctx->head] = nullptr;
  ctx->head = (ctx->head + 1) % kQueue;
  ctx->count--;

  const AVPixFmtDescriptor* d = av_pix_fmt_desc_get(static_cast<AVPixelFormat>(f->format));
  // Planar YUV 4:2:0 or 4:2:2, 8 to 10 bits: what the formats the app declares produce.
  // One plane per component (not NV12/P010, whose chroma is interleaved), samples of 8 to 10 bits.
  bool ok = d && !(d->flags & (AV_PIX_FMT_FLAG_RGB | AV_PIX_FMT_FLAG_HWACCEL | AV_PIX_FMT_FLAG_BE)) &&
            (d->flags & AV_PIX_FMT_FLAG_PLANAR) && d->nb_components == 3 && d->log2_chroma_w == 1 &&
            d->log2_chroma_h <= 1 && d->comp[0].depth >= 8 && d->comp[0].depth <= 10 && d->comp[0].plane == 0 &&
            d->comp[1].plane == 1 && d->comp[2].plane == 2;
  if (!ok) {
    LOGE("unsupported picture format %s", d ? d->name : "?");
    av_frame_free(&f);
    return kError;
  }
  int shift = d->comp[0].depth - 8;
  int vstep = d->log2_chroma_h == 1 ? 1 : 2;
  int width = f->width, height = f->height;
  int uv_width = (width + 1) / 2, uv_height = (height + 1) / 2;
  int y_stride = (width + 15) & ~15, uv_stride = (uv_width + 15) & ~15;
  int64_t pts = f->best_effort_timestamp != AV_NOPTS_VALUE ? f->best_effort_timestamp : f->pts;
  if (pts != AV_NOPTS_VALUE) env->SetLongField(output, time_field, pts);
  if (!env->CallBooleanMethod(output, init_for_yuv_frame, width, height, y_stride, uv_stride, Colorspace(f))) {
    av_frame_free(&f);
    return kError;
  }
  jobject buffer = env->GetObjectField(output, data_field);
  uint8_t* dst = buffer ? static_cast<uint8_t*>(env->GetDirectBufferAddress(buffer)) : nullptr;
  if (!dst) {
    av_frame_free(&f);
    return kError;
  }
  CopyPlane(f, 0, width, height, 1, shift, dst, y_stride);
  uint8_t* u = dst + (size_t)y_stride * height;
  uint8_t* v = u + (size_t)uv_stride * uv_height;
  // 4:2:2 has as many chroma rows as luma rows: one in two is kept (vstep).
  CopyPlane(f, 1, uv_width, uv_height, vstep, shift, u, uv_stride);
  CopyPlane(f, 2, uv_width, uv_height, vstep, shift, v, uv_stride);
  env->SetLongField(output, private_field, f->color_range == AVCOL_RANGE_JPEG ? 1 : 0);
  av_frame_free(&f);
  return kOk;
}

// The output buffer's picture into the Surface. 0, or -1.
VIDEO_FUNC(jint, nativeRender, jlong handle, jobject surface, jobject output) {
  Context* ctx = reinterpret_cast<Context*>(handle);
  if (!LoadIds(env, output)) return -1;
  // The window is asked of the Surface at every picture: a SurfaceView keeps the same Surface object when its window
  // is made again (the app back from the background), and the old window would be dead.
  ANativeWindow* window = ANativeWindow_fromSurface(env, surface);
  if (!window) return -1;
  if (window != ctx->window) {
    if (ctx->window) ANativeWindow_release(ctx->window);
    ctx->window = window;
    ctx->window_width = ctx->window_height = 0;
    ctx->window_space = -1;
  } else {
    ANativeWindow_release(window);
  }
  int width = env->GetIntField(output, width_field);
  int height = env->GetIntField(output, height_field);
  int y_stride = env->GetIntField(output, y_stride_field);
  int uv_stride = env->GetIntField(output, uv_stride_field);
  int space = env->GetIntField(output, colorspace_field) | (env->GetLongField(output, private_field) == 1 ? 16 : 0);
  jobject buffer = env->GetObjectField(output, data_field);
  const uint8_t* src = buffer ? static_cast<const uint8_t*>(env->GetDirectBufferAddress(buffer)) : nullptr;
  if (!src || width <= 0 || height <= 0) return -1;
  if (width != ctx->window_width || height != ctx->window_height) {
    // YV12 wants even sides: Android places the planes at stride * (height / 2), so an odd height would put them a
    // row further than the buffer allows (security audit V1, zone 12). The extra row and column repeat the last ones.
    if (ANativeWindow_setBuffersGeometry(ctx->window, (width + 1) & ~1, (height + 1) & ~1, kImageFormatYV12)) return -1;
    ctx->window_width = width;
    ctx->window_height = height;
  }
  if (space != ctx->window_space && set_data_space) {
    // ADataSpace: standard | transfer (SMPTE 170M) | range.
    int standard = 0;
    switch (space & 15) {
      case kColorspaceBt709:
        standard = 1 << 16;
        break;
      case kColorspaceBt2020:
        standard = 6 << 16;
        break;
      default:
        // BT.601: 525 lines (NTSC, 480 rows) or 625 (PAL, 576).
        standard = height <= 480 ? (4 << 16) : (2 << 16);
    }
    int range = (space & 16) ? (1 << 27) : (2 << 27);
    set_data_space(ctx->window, standard | (3 << 22) | range);
    ctx->window_space = space;
  }
  ANativeWindow_Buffer out;
  if (ANativeWindow_lock(ctx->window, &out, nullptr) || !out.bits) return -1;
  // Everything below is bounded by the buffer Android gave, whatever the picture says: as Android lays YV12 out, V
  // starts at stride * out.height and each chroma plane is out.height / 2 rows (rounded down, should it be odd).
  int out_height = out.height & ~1;
  int rows = height < out_height ? height : out_height;
  int cols = width < out.width ? width : out.width;
  if (rows <= 0 || cols <= 0) {
    ANativeWindow_unlockAndPost(ctx->window);
    return -1;
  }
  uint8_t* dst = static_cast<uint8_t*>(out.bits);
  for (int y = 0; y < rows; y++) {
    uint8_t* line = dst + (size_t)y * out.stride;
    memcpy(line, src + (size_t)y * y_stride, cols);
    if (cols < out.width && (cols & 1)) line[cols] = line[cols - 1];
  }
  if (rows < out_height && (rows & 1)) {
    memcpy(dst + (size_t)rows * out.stride, dst + (size_t)(rows - 1) * out.stride, cols + (cols < out.width && (cols & 1) ? 1 : 0));
  }
  int out_uv_stride = (out.stride / 2 + 15) & ~15;
  int out_uv_height = out_height / 2;
  int uv_rows = (rows + 1) / 2, uv_cols = (cols + 1) / 2;
  if (uv_rows > out_uv_height) uv_rows = out_uv_height;
  if (uv_cols > out.width / 2) uv_cols = out.width / 2;
  uint8_t* dst_v = dst + (size_t)out.stride * out.height;
  uint8_t* dst_u = dst_v + (size_t)out_uv_stride * out_uv_height;
  const uint8_t* src_u = src + (size_t)y_stride * height;
  const uint8_t* src_v = src_u + (size_t)uv_stride * ((height + 1) / 2);
  for (int y = 0; y < uv_rows; y++) {
    memcpy(dst_v + (size_t)y * out_uv_stride, src_v + (size_t)y * uv_stride, uv_cols);
    memcpy(dst_u + (size_t)y * out_uv_stride, src_u + (size_t)y * uv_stride, uv_cols);
  }
  return ANativeWindow_unlockAndPost(ctx->window) ? -1 : 0;
}

VIDEO_FUNC(void, nativeClose, jlong handle) {
  Context* ctx = reinterpret_cast<Context*>(handle);
  ClearQueue(ctx);
  avcodec_free_context(&ctx->codec);
  av_packet_free(&ctx->packet);
  if (ctx->window) ANativeWindow_release(ctx->window);
  delete ctx;
}
