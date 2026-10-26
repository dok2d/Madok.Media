package streaming

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// progressiveOK — можно ли играть файл напрямую (raw, range-запросами) без
// долгой предзагрузки. Большие MP4 с индексом (moov) В КОНЦЕ телевизор
// прогрессивно не тянул — для них клиент идёт в HLS. Но HLS-перепаковка в
// MPEG-TS теряет Dolby Vision, поэтому всё, что тянется напрямую, клиенту
// выгоднее играть напрямую: MP4/MOV с moov перед mdat (faststart) и
// Matroska/WebM (индекс находится через SeekHead без чтения всего файла).
func progressiveOK(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mkv", ".webm":
		return true
	case ".mp4", ".m4v", ".mov":
		f, err := os.Open(path)
		if err != nil {
			return false
		}
		defer f.Close()
		return moovBeforeMdat(f)
	}
	return false
}

// moovBeforeMdat обходит боксы верхнего уровня ISO BMFF и сообщает, встретился
// ли moov раньше mdat. Читает только заголовки боксов (по 16 байт).
func moovBeforeMdat(r io.ReadSeeker) bool {
	var off int64
	hdr := make([]byte, 16)
	for i := 0; i < 64; i++ { // боксов верхнего уровня единицы; страховка от мусора
		if _, err := r.Seek(off, io.SeekStart); err != nil {
			return false
		}
		if _, err := io.ReadFull(r, hdr[:8]); err != nil {
			return false
		}
		size := int64(binary.BigEndian.Uint32(hdr[:4]))
		typ := string(hdr[4:8])
		switch typ {
		case "moov":
			return true
		case "mdat":
			return false
		}
		switch size {
		case 0: // бокс до конца файла — дальше ничего нет
			return false
		case 1: // 64-битный размер
			if _, err := io.ReadFull(r, hdr[8:16]); err != nil {
				return false
			}
			size = int64(binary.BigEndian.Uint64(hdr[8:16]))
		}
		if size < 8 {
			return false
		}
		off += size
	}
	return false
}
