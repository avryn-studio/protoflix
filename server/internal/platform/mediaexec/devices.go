package mediaexec

import (
	"path/filepath"
	"strings"
)

// videoDevices keeps, of the devices found, the V4L2 nodes that convert
// memory to memory (decoders, encoders, scalers: the Pixel's MFC is
// s5p-mfc-dec and -enc) and the media controllers of the same hardware, which
// stateless decoders need. Not a webcam, a capture card or a tuner: an engine
// reads files, it has no business with what a camera sees (audit V1, zone 12).
// sys is where sysfs lies; m2m says whether a node converts memory to memory.
func videoDevices(found []string, sys string, m2m func(string) bool) []string {
	var out []string
	hardware := map[string]bool{} // the devices behind the nodes kept
	for _, d := range found {
		name := filepath.Base(d)
		if !strings.HasPrefix(name, "video") {
			continue
		}
		if m2m(d) {
			out = append(out, d)
			if hw := deviceOf(sys, "video4linux", name); hw != "" {
				hardware[hw] = true
			}
		}
	}
	for _, d := range found {
		name := filepath.Base(d)
		switch {
		case strings.HasPrefix(name, "video"):
		case strings.HasPrefix(name, "media"):
			if hw := deviceOf(sys, "media", name); hw != "" && hardware[hw] {
				out = append(out, d)
			}
		default:
			out = append(out, d)
		}
	}
	return out
}

// deviceOf is the hardware behind a node, by its class in sysfs, "" if unknown.
func deviceOf(sys, class, name string) string {
	hw, err := filepath.EvalSymlinks(filepath.Join(sys, "class", class, name, "device"))
	if err != nil {
		return ""
	}
	return hw
}

// isM2M is the real test of a node (VIDIOC_QUERYCAP).
func isM2M(path string) bool {
	caps, err := queryCaps(path)
	return err == nil && caps&(capVideoM2M|capVideoM2MMplane) != 0
}

// V4L2 capabilities (linux/videodev2.h).
const (
	capVideoM2MMplane = 0x00004000
	capVideoM2M       = 0x00008000
	capDeviceCaps     = 0x80000000
)
