//go:build darwin && cgo

package utils

/*
#include <sys/attr.h>
#include <sys/vnode.h>
#include <unistd.h>

static int mac_cleanup_list_dir(int fd, void *buf, size_t size) {
	struct attrlist want = {
		.bitmapcount = ATTR_BIT_MAP_COUNT,
		.commonattr = ATTR_CMN_RETURNED_ATTRS | ATTR_CMN_NAME | ATTR_CMN_ERROR |
			ATTR_CMN_OBJTYPE | ATTR_CMN_MODTIME,
		.fileattr = ATTR_FILE_DATALENGTH,
	};
	return getattrlistbulk(fd, &want, buf, size, 0);
}
*/
import "C"

import (
	"encoding/binary"
	"io"
	"os"
	"time"
	"unsafe"

	"github.com/2ykwang/mac-cleanup-go/internal/logger"
)

const (
	bulkCommonAttrs = C.ATTR_CMN_NAME | C.ATTR_CMN_OBJTYPE | C.ATTR_CMN_MODTIME

	// Each entry starts with its u32 length and a 20-byte attribute_set_t.
	bulkCommonOffset = 4
	bulkFileOffset   = 16
	bulkDataOffset   = 24
)

// readBulk gets names, sizes and times for a whole directory in a few calls.
// It reports false when the caller must use readEach instead.
func (w *dirWalk) readBulk(file *os.File, prefix string, buf []byte) (dirRead, bool) {
	var read dirRead
	for {
		count, err := C.mac_cleanup_list_dir(C.int(file.Fd()), unsafe.Pointer(&buf[0]), C.size_t(len(buf)))
		if count < 0 {
			logger.Debug("bulk directory read failed", "path", prefix, "error", err)
			break
		}
		if count == 0 {
			return read, true
		}
		if !w.addBulkEntries(&read, prefix, buf, int(count)) {
			logger.Debug("bulk directory read missed attributes", "path", prefix)
			break
		}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return dirRead{}, true // the listing can't restart, so skip this directory
	}
	return dirRead{}, false
}

// addBulkEntries parses the packed entries, which hold the requested attributes
// in attrlist(2) order. It reports false if an entry lacks one of them.
func (w *dirWalk) addBulkEntries(read *dirRead, prefix string, buf []byte, count int) bool {
	for range count {
		entry := buf[:binary.NativeEndian.Uint32(buf)]
		buf = buf[len(entry):]

		common := binary.NativeEndian.Uint32(entry[bulkCommonOffset:])
		if common&C.ATTR_CMN_ERROR != 0 || common&bulkCommonAttrs != bulkCommonAttrs {
			return false
		}

		data := entry[bulkDataOffset:]
		nameStart := binary.NativeEndian.Uint32(data)
		nameLen := binary.NativeEndian.Uint32(data[4:])
		name := string(data[nameStart : nameStart+nameLen-1]) // drop the trailing NUL
		if binary.NativeEndian.Uint32(data[8:]) == C.VDIR {
			read.subDirs = append(read.subDirs, prefix+name)
			continue
		}

		if binary.NativeEndian.Uint32(entry[bulkFileOffset:])&C.ATTR_FILE_DATALENGTH == 0 {
			return false
		}
		seconds := int64(binary.NativeEndian.Uint64(data[12:]))
		nanos := int64(binary.NativeEndian.Uint64(data[20:]))
		size := int64(binary.NativeEndian.Uint64(data[28:]))
		w.add(read, name, size, time.Unix(seconds, nanos))
	}
	return true
}
