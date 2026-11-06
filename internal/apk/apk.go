// Package apk — минимальный парсер бинарного AndroidManifest.xml внутри APK:
// достаёт versionCode/versionName для эндпоинта /app/version (кнопка
// «Обновить» в мобильном клиенте). Никаких внешних зависимостей.
package apk

import (
	"archive/zip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"unicode/utf16"
)

type Info struct {
	VersionCode int64  `json:"version_code"`
	VersionName string `json:"version_name"`
}

// ParseInfo читает AndroidManifest.xml из APK (zip) и возвращает версию.
func ParseInfo(path string) (*Info, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != "AndroidManifest.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		return parseManifest(data)
	}
	return nil, errors.New("AndroidManifest.xml не найден в APK")
}

const (
	chunkStringPool = 0x0001
	chunkXML        = 0x0003
	chunkStartTag   = 0x0102
	typeString      = 0x03
)

func parseManifest(b []byte) (*Info, error) {
	u16 := func(off int) int {
		if off+2 > len(b) {
			return -1
		}
		return int(binary.LittleEndian.Uint16(b[off:]))
	}
	u32 := func(off int) int64 {
		if off+4 > len(b) {
			return -1
		}
		return int64(binary.LittleEndian.Uint32(b[off:]))
	}
	if u16(0) != chunkXML {
		return nil, errors.New("не бинарный XML")
	}
	total := int(u32(4))
	if total > len(b) {
		total = len(b)
	}
	var strs []string
	info := &Info{}
	str := func(i int64) string {
		if i >= 0 && int(i) < len(strs) {
			return strs[int(i)]
		}
		return ""
	}

	off := u16(2) // headerSize корневого чанка
	for off+8 <= total {
		ctype := u16(off)
		hsize := u16(off + 2)
		csize := int(u32(off + 4))
		if ctype < 0 || csize < 8 || off+csize > total {
			break
		}
		switch ctype {
		case chunkStringPool:
			strs = parseStringPool(b[off : off+csize])
		case chunkStartTag:
			p := off + hsize // ResXMLTree_attrExt
			nameIdx := u32(p + 4)
			attrStart := u16(p + 8)
			attrSize := u16(p + 10)
			attrCount := u16(p + 12)
			if str(nameIdx) == "manifest" && attrSize >= 20 {
				for i := 0; i < attrCount; i++ {
					a := p + attrStart + i*attrSize
					if a+20 > total {
						break
					}
					aname := str(u32(a + 4))
					rawIdx := u32(a + 8)
					dataType := b[a+15]
					data := u32(a + 16)
					switch aname {
					case "versionCode":
						info.VersionCode = data
					case "versionName":
						if dataType == typeString {
							info.VersionName = str(data)
						} else if uint32(rawIdx) != 0xFFFFFFFF {
							info.VersionName = str(rawIdx)
						}
					}
				}
				if info.VersionCode > 0 {
					return info, nil
				}
			}
		}
		off += csize
	}
	return nil, fmt.Errorf("versionCode не найден в манифесте")
}

func parseStringPool(c []byte) []string {
	if len(c) < 28 {
		return nil
	}
	u16 := func(off int) int { return int(binary.LittleEndian.Uint16(c[off:])) }
	u32 := func(off int) int { return int(binary.LittleEndian.Uint32(c[off:])) }
	hsize := u16(2)
	count := u32(8)
	flags := u32(16)
	stringsStart := u32(20)
	isUTF8 := flags&(1<<8) != 0
	if count <= 0 || count > 1<<20 {
		return nil
	}
	out := make([]string, count)
	for i := 0; i < count; i++ {
		offPos := hsize + 4*i
		if offPos+4 > len(c) {
			break
		}
		p := stringsStart + u32(offPos)
		if p < 0 || p >= len(c) {
			continue
		}
		if isUTF8 {
			// два varint-а: длина в utf16-символах, затем в байтах
			q := p
			if c[q]&0x80 != 0 {
				q += 2
			} else {
				q++
			}
			if q >= len(c) {
				continue
			}
			var bl int
			if c[q]&0x80 != 0 {
				if q+2 > len(c) {
					continue
				}
				bl = int(c[q]&0x7F)<<8 | int(c[q+1])
				q += 2
			} else {
				bl = int(c[q])
				q++
			}
			if q+bl > len(c) {
				continue
			}
			out[i] = string(c[q : q+bl])
		} else {
			if p+2 > len(c) {
				continue // length word past the end of the pool
			}
			l := u16(p)
			q := p + 2
			if l&0x8000 != 0 { // длинная строка: 32-битная длина
				if q+2 > len(c) {
					continue
				}
				l = (l&0x7FFF)<<16 | u16(q)
				q += 2
			}
			if q+2*l > len(c) {
				continue
			}
			u := make([]uint16, l)
			for k := 0; k < l; k++ {
				u[k] = binary.LittleEndian.Uint16(c[q+2*k:])
			}
			out[i] = string(utf16.Decode(u))
		}
	}
	return out
}
