//go:build ignore

// Generates rsrc_windows_amd64.syso containing the multi-size Windows app icon
// (RT_ICON + RT_GROUP_ICON) directly from desktop.RenderAppIconPNG with zero
// external tools or dependencies.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"

	"ai-quota-monitor/internal/desktop"
)

const (
	rtIcon      = 3
	rtGroupIcon = 14
	langNeutral = 0x0409 // en-US
)

type resItem struct {
	typeID uint32
	nameID uint32
	langID uint32
	data   []byte
}

func buildGroupIcon(sizes []int, pngs [][]byte) []byte {
	var buf bytes.Buffer
	// GRPICONDIR header: reserved=0, type=1 (icon), count=len(sizes)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(sizes)))
	for i, sz := range sizes {
		w := byte(sz)
		if sz >= 256 {
			w = 0
		}
		// GRPICONDIRENTRY (14 bytes)
		buf.WriteByte(w)                                                 // bWidth
		buf.WriteByte(w)                                                 // bHeight
		buf.WriteByte(0)                                                 // bColorCount
		buf.WriteByte(0)                                                 // bReserved
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))           // wPlanes
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))          // wBitCount
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(pngs[i]))) // dwBytesInRes
		_ = binary.Write(&buf, binary.LittleEndian, uint16(i+1))         // nID
	}
	return buf.Bytes()
}

func buildRsrcSection(items []resItem) ([]byte, []uint32) {
	// Group items by typeID -> nameID -> langID (items already sorted by typeID, nameID).
	type nameGroup struct {
		nameID uint32
		item   resItem
	}
	type typeGroup struct {
		typeID uint32
		names  []nameGroup
	}
	var groups []typeGroup
	for _, it := range items {
		if len(groups) == 0 || groups[len(groups)-1].typeID != it.typeID {
			groups = append(groups, typeGroup{typeID: it.typeID})
		}
		g := &groups[len(groups)-1]
		g.names = append(g.names, nameGroup{nameID: it.nameID, item: it})
	}

	// Calculate layout offsets inside .rsrc section:
	// 1. Root dir (16 + 8*len(groups))
	// 2. For each type group: Name dir (16 + 8*len(names))
	// 3. For each item: Lang dir (16 + 8*1)
	// 4. For each item: IMAGE_RESOURCE_DATA_ENTRY (16 bytes)
	// 5. Raw data payloads (4-byte aligned)
	off := uint32(16 + 8*len(groups))
	nameDirOffs := make([]uint32, len(groups))
	for i, g := range groups {
		nameDirOffs[i] = off
		off += uint32(16 + 8*len(g.names))
	}
	langDirOffs := make([]uint32, len(items))
	for i := range items {
		langDirOffs[i] = off
		off += 16 + 8
	}
	dataEntryOffs := make([]uint32, len(items))
	for i := range items {
		dataEntryOffs[i] = off
		off += 16
	}
	dataOffs := make([]uint32, len(items))
	for i, it := range items {
		off = (off + 3) &^ 3
		dataOffs[i] = off
		off += uint32(len(it.data))
	}

	var buf bytes.Buffer
	writeDirHeader := func(numID uint16) {
		_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // Characteristics
		_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // TimeDateStamp
		_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // MajorVersion
		_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // MinorVersion
		_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // NumberOfNamedEntries
		_ = binary.Write(&buf, binary.LittleEndian, numID)     // NumberOfIdEntries
	}

	// 1. Root directory
	writeDirHeader(uint16(len(groups)))
	for i, g := range groups {
		_ = binary.Write(&buf, binary.LittleEndian, g.typeID)
		_ = binary.Write(&buf, binary.LittleEndian, nameDirOffs[i]|0x80000000)
	}

	// 2. Name directories
	itemIdx := 0
	for _, g := range groups {
		writeDirHeader(uint16(len(g.names)))
		for _, ng := range g.names {
			_ = binary.Write(&buf, binary.LittleEndian, ng.nameID)
			_ = binary.Write(&buf, binary.LittleEndian, langDirOffs[itemIdx]|0x80000000)
			itemIdx++
		}
	}

	// 3. Language directories
	for i, it := range items {
		writeDirHeader(1)
		_ = binary.Write(&buf, binary.LittleEndian, it.langID)
		_ = binary.Write(&buf, binary.LittleEndian, dataEntryOffs[i])
	}

	// 4. Data entries (record relocation offsets for OffsetToData field)
	relocOffs := make([]uint32, len(items))
	for i, it := range items {
		relocOffs[i] = uint32(buf.Len())
		_ = binary.Write(&buf, binary.LittleEndian, dataOffs[i])        // OffsetToData (RVA via ADDR32NB reloc)
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(it.data))) // Size
		_ = binary.Write(&buf, binary.LittleEndian, uint32(0))          // CodePage
		_ = binary.Write(&buf, binary.LittleEndian, uint32(0))          // Reserved
	}

	// 5. Payloads
	for i, it := range items {
		for uint32(buf.Len()) < dataOffs[i] {
			buf.WriteByte(0)
		}
		buf.Write(it.data)
	}

	return buf.Bytes(), relocOffs
}

func buildCOFFAMD64(rsrc []byte, relocOffs []uint32) []byte {
	const (
		fileHeaderSize    = 20
		sectionHeaderSize = 40
		relocEntrySize    = 10
		symbolSize        = 18
	)
	rawDataPtr := uint32(fileHeaderSize + sectionHeaderSize)
	relocPtr := rawDataPtr + uint32(len(rsrc))
	symTablePtr := relocPtr + uint32(len(relocOffs)*relocEntrySize)

	var buf bytes.Buffer
	// IMAGE_FILE_HEADER
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0x8664))     // Machine = AMD64
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))          // NumberOfSections
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))          // TimeDateStamp
	_ = binary.Write(&buf, binary.LittleEndian, symTablePtr)        // PointerToSymbolTable
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))          // NumberOfSymbols
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))          // SizeOfOptionalHeader
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0x0000))     // Characteristics

	// IMAGE_SECTION_HEADER (.rsrc)
	var name [8]byte
	copy(name[:], ".rsrc")
	buf.Write(name[:])
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))          // VirtualSize
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))          // VirtualAddress
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(rsrc)))  // SizeOfRawData
	_ = binary.Write(&buf, binary.LittleEndian, rawDataPtr)         // PointerToRawData
	_ = binary.Write(&buf, binary.LittleEndian, relocPtr)           // PointerToRelocations
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))          // PointerToLinenumbers
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(relocOffs))) // NumberOfRelocations
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))          // NumberOfLinenumbers
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0x40000040)) // CNT_INITIALIZED_DATA | MEM_READ

	// Section raw data
	buf.Write(rsrc)

	// Relocations (IMAGE_REL_AMD64_ADDR32NB = 3, pointing to symbol 0 ".rsrc")
	for _, ro := range relocOffs {
		_ = binary.Write(&buf, binary.LittleEndian, ro)        // VirtualAddress
		_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // SymbolTableIndex (.rsrc)
		_ = binary.Write(&buf, binary.LittleEndian, uint16(3)) // Type = IMAGE_REL_AMD64_ADDR32NB
	}

	// Symbol table (1 symbol: ".rsrc", section 1, static)
	buf.Write(name[:])
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // Value
	_ = binary.Write(&buf, binary.LittleEndian, int16(1))  // SectionNumber
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // Type
	buf.WriteByte(3)                                       // StorageClass = IMAGE_SYM_CLASS_STATIC
	buf.WriteByte(0)                                       // NumberOfAuxSymbols

	// String table (4 bytes: total size = 4)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(4))

	return buf.Bytes()
}

func main() {
	sizes := []int{16, 32, 48, 256}
	pngs := make([][]byte, len(sizes))
	items := make([]resItem, 0, len(sizes)+1)
	for i, sz := range sizes {
		pngs[i] = desktop.RenderAppIconPNG(sz)
		items = append(items, resItem{
			typeID: rtIcon,
			nameID: uint32(i + 1),
			langID: langNeutral,
			data:   pngs[i],
		})
	}
	items = append(items, resItem{
		typeID: rtGroupIcon,
		nameID: 1,
		langID: langNeutral,
		data:   buildGroupIcon(sizes, pngs),
	})

	rsrc, relocs := buildRsrcSection(items)
	coff := buildCOFFAMD64(rsrc, relocs)
	if err := os.WriteFile("rsrc_windows_amd64.syso", coff, 0644); err != nil {
		fmt.Fprintf(os.Stderr, "write rsrc_windows_amd64.syso failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Generated rsrc_windows_amd64.syso (%d bytes, %d icon sizes)\n", len(coff), len(sizes))
}
