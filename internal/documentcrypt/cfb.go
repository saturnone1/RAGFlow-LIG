package documentcrypt

import (
	"bytes"
	"encoding/binary"
	"strings"
	"unicode/utf16"
)

const (
	cfbFreeSect   = 0xFFFFFFFF
	cfbEndOfChain = 0xFFFFFFFE
	cfbFatSect    = 0xFFFFFFFD
	cfbDifSect    = 0xFFFFFFFC
	cfbMaxSector  = 0xFFFFFFFA
	cfbNoStream   = 0xFFFFFFFF
	cfbMaxEntries = 1 << 16
	cfbMaxSize    = 1 << 30
)

var cfbSignature = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}

// cfbRun is a contiguous byte range of the container file.
type cfbRun struct{ off, n int }

// cfbStream locates one stream inside the container file, so that it can be
// read and patched in place without rewriting the compound file layout.
type cfbStream struct {
	path string
	size int
	runs []cfbRun
}

type cfbFile struct {
	data    []byte
	streams map[string]*cfbStream
}

func isCFB(data []byte) bool { return len(data) >= 512 && bytes.HasPrefix(data, cfbSignature) }

type cfbEntry struct {
	name               string
	kind               byte
	left, right, child uint32
	start              uint32
	size               uint64
}

// parseCFB indexes the streams of a version 3 or 4 compound file. data is
// retained and patched by writeStream; callers pass a private copy when the
// original bytes must stay untouched.
func parseCFB(data []byte) (*cfbFile, error) {
	if !isCFB(data) || len(data) > cfbMaxSize {
		return nil, errCorrupt("not a valid compound file")
	}
	shift := binary.LittleEndian.Uint16(data[30:])
	miniShift := binary.LittleEndian.Uint16(data[32:])
	if (shift != 9 && shift != 12) || miniShift != 6 {
		return nil, errCorrupt("unsupported compound file sector size")
	}
	sectorSize := 1 << shift
	miniSize := 1 << miniShift
	sectorOffset := func(sector uint32) (int, bool) {
		off := (int64(sector) + 1) << shift
		if sector > cfbMaxSector || off+int64(sectorSize) > int64(len(data)) {
			return 0, false
		}
		return int(off), true
	}

	fatCount := binary.LittleEndian.Uint32(data[44:])
	dirStart := binary.LittleEndian.Uint32(data[48:])
	miniCutoff := binary.LittleEndian.Uint32(data[56:])
	miniFatStart := binary.LittleEndian.Uint32(data[60:])
	miniFatCount := binary.LittleEndian.Uint32(data[64:])
	difStart := binary.LittleEndian.Uint32(data[68:])
	difCount := binary.LittleEndian.Uint32(data[72:])
	if int64(fatCount)*int64(sectorSize) > int64(len(data))*4 || int64(difCount)*int64(sectorSize) > int64(len(data)) {
		return nil, errCorrupt("compound file allocation tables are damaged")
	}

	fatSectors := make([]uint32, 0, fatCount)
	for i := 0; i < 109 && uint32(len(fatSectors)) < fatCount; i++ {
		fatSectors = append(fatSectors, binary.LittleEndian.Uint32(data[76+4*i:]))
	}
	for next, seen := difStart, uint32(0); uint32(len(fatSectors)) < fatCount && next <= cfbMaxSector; seen++ {
		off, ok := sectorOffset(next)
		if !ok || seen >= difCount {
			return nil, errCorrupt("compound file allocation tables are damaged")
		}
		per := sectorSize/4 - 1
		for i := 0; i < per && uint32(len(fatSectors)) < fatCount; i++ {
			fatSectors = append(fatSectors, binary.LittleEndian.Uint32(data[off+4*i:]))
		}
		next = binary.LittleEndian.Uint32(data[off+4*per:])
	}
	fat := make([]uint32, 0, len(fatSectors)*sectorSize/4)
	for _, s := range fatSectors {
		off, ok := sectorOffset(s)
		if !ok {
			return nil, errCorrupt("compound file allocation tables are damaged")
		}
		for i := 0; i < sectorSize/4; i++ {
			fat = append(fat, binary.LittleEndian.Uint32(data[off+4*i:]))
		}
	}

	chain := func(start uint32, table []uint32) ([]uint32, bool) {
		var out []uint32
		for s := start; s <= cfbMaxSector; {
			if int(s) >= len(table) || len(out) > len(table) {
				return nil, false
			}
			out = append(out, s)
			s = table[s]
		}
		return out, true
	}
	sectorRuns := func(sectors []uint32) ([]cfbRun, bool) {
		runs := make([]cfbRun, 0, len(sectors))
		for _, s := range sectors {
			off, ok := sectorOffset(s)
			if !ok {
				return nil, false
			}
			if n := len(runs); n > 0 && runs[n-1].off+runs[n-1].n == off {
				runs[n-1].n += sectorSize
			} else {
				runs = append(runs, cfbRun{off, sectorSize})
			}
		}
		return runs, true
	}

	dirSectors, ok := chain(dirStart, fat)
	if !ok {
		return nil, errCorrupt("compound file directory is damaged")
	}
	var entries []cfbEntry
	for _, s := range dirSectors {
		off, ok := sectorOffset(s)
		if !ok {
			return nil, errCorrupt("compound file directory is damaged")
		}
		for i := 0; i+128 <= sectorSize && len(entries) <= cfbMaxEntries; i += 128 {
			raw := data[off+i : off+i+128]
			nameLen := int(binary.LittleEndian.Uint16(raw[64:]))
			entry := cfbEntry{kind: raw[66]}
			if nameLen >= 2 && nameLen <= 64 {
				units := make([]uint16, (nameLen-2)/2)
				for j := range units {
					units[j] = binary.LittleEndian.Uint16(raw[2*j:])
				}
				entry.name = string(utf16.Decode(units))
			}
			entry.left = binary.LittleEndian.Uint32(raw[68:])
			entry.right = binary.LittleEndian.Uint32(raw[72:])
			entry.child = binary.LittleEndian.Uint32(raw[76:])
			entry.start = binary.LittleEndian.Uint32(raw[116:])
			entry.size = binary.LittleEndian.Uint64(raw[120:])
			if shift == 9 {
				entry.size &= 0xFFFFFFFF
			}
			entries = append(entries, entry)
		}
	}
	if len(entries) == 0 || entries[0].kind != 5 {
		return nil, errCorrupt("compound file root entry is missing")
	}

	var miniFat []uint32
	if miniFatCount > 0 {
		sectors, ok := chain(miniFatStart, fat)
		if !ok {
			return nil, errCorrupt("compound file mini allocation table is damaged")
		}
		for _, s := range sectors {
			off, ok := sectorOffset(s)
			if !ok {
				return nil, errCorrupt("compound file mini allocation table is damaged")
			}
			for i := 0; i < sectorSize/4; i++ {
				miniFat = append(miniFat, binary.LittleEndian.Uint32(data[off+4*i:]))
			}
		}
	}
	var miniRuns []cfbRun
	if entries[0].size > 0 {
		sectors, ok := chain(entries[0].start, fat)
		if !ok {
			return nil, errCorrupt("compound file mini stream is damaged")
		}
		if miniRuns, ok = sectorRuns(sectors); !ok {
			return nil, errCorrupt("compound file mini stream is damaged")
		}
	}
	miniOffset := func(miniSector uint32) (int, bool) {
		pos := int64(miniSector) * int64(miniSize)
		for _, run := range miniRuns {
			if pos < int64(run.n) {
				if pos+int64(miniSize) > int64(run.n) {
					return 0, false
				}
				return run.off + int(pos), true
			}
			pos -= int64(run.n)
		}
		return 0, false
	}

	file := &cfbFile{data: data, streams: map[string]*cfbStream{}}
	visited := map[uint32]bool{}
	var walk func(id uint32, prefix string) error
	walk = func(id uint32, prefix string) error {
		if id == cfbNoStream {
			return nil
		}
		if int(id) >= len(entries) || visited[id] {
			return errCorrupt("compound file directory is damaged")
		}
		visited[id] = true
		entry := entries[id]
		if err := walk(entry.left, prefix); err != nil {
			return err
		}
		path := prefix + entry.name
		switch entry.kind {
		case 2:
			stream := &cfbStream{path: path, size: int(entry.size)}
			if entry.size > uint64(len(data)) {
				return errCorrupt("compound file stream size is invalid")
			}
			if entry.size < uint64(miniCutoff) {
				sectors, ok := chain(entry.start, miniFat)
				if entry.size == 0 {
					sectors, ok = nil, true
				}
				if !ok || len(sectors)*miniSize < stream.size {
					return errCorrupt("compound file stream is damaged")
				}
				for _, s := range sectors {
					off, ok := miniOffset(s)
					if !ok {
						return errCorrupt("compound file stream is damaged")
					}
					if n := len(stream.runs); n > 0 && stream.runs[n-1].off+stream.runs[n-1].n == off {
						stream.runs[n-1].n += miniSize
					} else {
						stream.runs = append(stream.runs, cfbRun{off, miniSize})
					}
				}
			} else {
				sectors, ok := chain(entry.start, fat)
				if !ok || len(sectors)*sectorSize < stream.size {
					return errCorrupt("compound file stream is damaged")
				}
				if stream.runs, ok = sectorRuns(sectors); !ok {
					return errCorrupt("compound file stream is damaged")
				}
			}
			file.streams[strings.ToLower(path)] = stream
		case 1:
			if err := walk(entry.child, path+"/"); err != nil {
				return err
			}
		}
		return walk(entry.right, prefix)
	}
	if err := walk(entries[0].child, ""); err != nil {
		return nil, err
	}
	return file, nil
}

func (f *cfbFile) stream(path string) *cfbStream { return f.streams[strings.ToLower(path)] }

func (f *cfbFile) read(s *cfbStream) []byte {
	out := make([]byte, 0, s.size)
	for _, run := range s.runs {
		out = append(out, f.data[run.off:run.off+run.n]...)
	}
	return out[:s.size]
}

// write replaces the stream content in place; len(content) must equal the
// stream size.
func (f *cfbFile) write(s *cfbStream, content []byte) {
	rest := content
	for _, run := range s.runs {
		n := copy(f.data[run.off:run.off+run.n], rest)
		rest = rest[n:]
	}
}
