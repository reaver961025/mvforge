package webviewcheck

import (
	"encoding/binary"
	"errors"
	"os"
	"sort"
	"strings"
)

// parseNeeded reads the ELF dynamic section and returns the DT_NEEDED
// library names. Pure Go: no exec of readelf/objdump needed.
func parseNeeded(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	// ELF header
	var ident [16]byte
	if _, err := f.ReadAt(ident[:], 0); err != nil {
		return nil, err
	}
	if string(ident[:4]) != "\x7fELF" {
		return nil, errors.New("no es un ELF")
	}
	var class, data byte = ident[4], ident[5]
	var bo binary.ByteOrder = binary.LittleEndian
	if data == 2 {
		bo = binary.BigEndian
	}
	is64 := class == 2

	var phOff int64
	var phEntSize, phNum uint16
	if is64 {
		var h [64]byte
		if _, err := f.ReadAt(h[:], 0); err != nil {
			return nil, err
		}
		phOff = int64(bo.Uint64(h[32:]))
		phEntSize = bo.Uint16(h[54:])
		phNum = bo.Uint16(h[56:])
	} else {
		var h [52]byte
		if _, err := f.ReadAt(h[:], 0); err != nil {
			return nil, err
		}
		phOff = int64(bo.Uint32(h[28:]))
		phEntSize = bo.Uint16(h[42:])
		phNum = bo.Uint16(h[44:])
	}

	// program headers -> PT_DYNAMIC
	type dynEnt struct {
		tag int64
		val uint64
	}
	var dyn []dynEnt
	for i := uint16(0); i < phNum; i++ {
		off := phOff + int64(i)*int64(phEntSize)
		var pType uint32
		var pOffset uint64
		if is64 {
			var ph [56]byte
			if _, err := f.ReadAt(ph[:], off); err != nil {
				return nil, err
			}
			pType = bo.Uint32(ph[0:])
			pOffset = bo.Uint64(ph[8:])
		} else {
			var ph [32]byte
			if _, err := f.ReadAt(ph[:], off); err != nil {
				return nil, err
			}
			pType = bo.Uint32(ph[0:])
			pOffset = uint64(bo.Uint32(ph[4:]))
		}
		if pType != 2 { // PT_DYNAMIC
			continue
		}
		entSize := 8
		if is64 {
			entSize = 16
		}
		buf := make([]byte, entSize)
		for o := uint64(0); ; o += uint64(entSize) {
			if _, err := f.ReadAt(buf, int64(pOffset+o)); err != nil {
				return nil, err
			}
			var tag int64
			var val uint64
			if is64 {
				tag = int64(bo.Uint64(buf[0:]))
				val = bo.Uint64(buf[8:])
			} else {
				tag = int64(bo.Uint32(buf[0:]))
				val = uint64(bo.Uint32(buf[4:]))
			}
			if tag == 0 { // DT_NULL
				break
			}
			dyn = append(dyn, dynEnt{tag, val})
		}
	}
	if len(dyn) == 0 {
		return nil, errors.New("sin PT_DYNAMIC")
	}

	// DT_STRTAB + DT_STRSZ
	var strTab, strSz uint64
	for _, d := range dyn {
		if d.tag == 5 { // DT_STRTAB
			strTab = d.val
		}
		if d.tag == 10 { // DT_STRSZ
			strSz = d.val
		}
	}
	if strSz == 0 {
		return nil, errors.New("sin DT_STRSZ")
	}
	strs := make([]byte, strSz)
	if _, err := f.ReadAt(strs, int64(strTab)); err != nil {
		// Some ELFs use vaddr instead of file offset; try to translate via
		// PT_LOAD segments.
		fixed, ferr := vaddrToFileOffset(f, is64, bo, phOff, phEntSize, phNum, strTab)
		if ferr != nil {
			return nil, err
		}
		if _, err := f.ReadAt(strs, fixed); err != nil {
			return nil, err
		}
	}

	var out []string
	for _, d := range dyn {
		if d.tag == 1 { // DT_NEEDED
			if int(d.val) < len(strs) {
				end := int(d.val)
				for end < len(strs) && strs[end] != 0 {
					end++
				}
				out = append(out, string(strs[d.val:end]))
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// vaddrToFileOffset translates a virtual address to a file offset using the
// PT_LOAD program headers.
func vaddrToFileOffset(f *os.File, is64 bool, bo binary.ByteOrder, phOff int64, phEntSize, phNum uint16, vaddr uint64) (int64, error) {
	for i := uint16(0); i < phNum; i++ {
		off := phOff + int64(i)*int64(phEntSize)
		var pType uint32
		var pOffset, pVaddr, pFilesz uint64
		if is64 {
			var ph [56]byte
			if _, err := f.ReadAt(ph[:], off); err != nil {
				return 0, err
			}
			pType = bo.Uint32(ph[0:])
			pOffset = bo.Uint64(ph[8:])
			pVaddr = bo.Uint64(ph[16:])
			pFilesz = bo.Uint64(ph[32:])
		} else {
			var ph [32]byte
			if _, err := f.ReadAt(ph[:], off); err != nil {
				return 0, err
			}
			pType = bo.Uint32(ph[0:])
			pOffset = uint64(bo.Uint32(ph[4:]))
			pVaddr = uint64(bo.Uint32(ph[8:]))
			pFilesz = uint64(bo.Uint32(ph[16:]))
		}
		if pType == 1 && vaddr >= pVaddr && vaddr < pVaddr+pFilesz { // PT_LOAD
			return int64(pOffset + (vaddr - pVaddr)), nil
		}
	}
	return 0, errors.New("vaddr fuera de PT_LOAD")
}

// hasLibPrefix checks whether any NEEDED lib starts with the given prefix.
func hasLibPrefix(needed []string, prefix string) bool {
	for _, n := range needed {
		if strings.HasPrefix(n, prefix) {
			return true
		}
	}
	return false
}
