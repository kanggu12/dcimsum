//go:build ignore

// gen writes SMBIOS tables in the form "dmidecode --dump-bin" writes them, for two kinds of
// server that a container cannot show: one with DDR4 modules and one with DDR5. dmidecode then
// reads them with --from-dump and prints its usual text, which is what the parser tests read.
// The tables follow the SMBIOS 3.5 specification (DSP0134); the values are made up.
//
//	go run ./internal/collect/parse/testdata/smbios/gen.go <folder>
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
)

// table builds the structures of one table.
type table struct {
	buf    bytes.Buffer
	handle uint16
}

// add appends a structure: its formatted part (without the 4-byte header) and its strings.
func (t *table) add(typ byte, body []byte, strs ...string) uint16 {
	h := t.handle
	t.handle++
	t.buf.WriteByte(typ)
	t.buf.WriteByte(byte(4 + len(body)))
	binary.Write(&t.buf, binary.LittleEndian, h)
	t.buf.Write(body)
	if len(strs) == 0 {
		t.buf.Write([]byte{0, 0})
		return h
	}
	for _, s := range strs {
		// An empty string would end the set early: a field without text has index 0 instead.
		if s == "" {
			panic("smbios: empty string in a structure")
		}
		t.buf.WriteString(s)
		t.buf.WriteByte(0)
	}
	t.buf.WriteByte(0)
	return h
}

// w is a little-endian writer for a formatted part.
type w struct{ bytes.Buffer }

func (b *w) u8(v byte)    { b.WriteByte(v) }
func (b *w) u16(v uint16) { binary.Write(b, binary.LittleEndian, v) }
func (b *w) u32(v uint32) { binary.Write(b, binary.LittleEndian, v) }
func (b *w) u64(v uint64) { binary.Write(b, binary.LittleEndian, v) }

// dimm is one memory slot.
type dimm struct {
	locator, bank     string
	sizeMB            uint32 // 0: no module
	typ               byte   // 0x1A DDR4, 0x22 DDR5
	speed, configured uint16
	maker, serial     string
	part              string
	rank              byte
	mv                uint16
	makerID           uint16 // JEDEC bank and code, as SMBIOS stores them
}

// profile is one machine.
type profile struct {
	smbiosMinor              byte
	biosVendor, biosVersion  string
	biosDate                 string
	sysMaker, sysProduct     string
	sysVersion, sysSerial    string
	sysSKU, sysFamily        string
	uuid                     [16]byte
	boardMaker, boardProduct string
	boardVersion, boardSer   string
	chassisMaker             string
	chassisSerial, chassisAT string
	cpus                     []cpu
	maxCapacityBytes         uint64
	dimms                    [][]dimm // per memory array
}

type cpu struct {
	socket, maker, version string
	family                 uint16
	id                     uint64
	maxMHz, curMHz, extMHz uint16
	cores, threads         uint16
	populated              bool
}

func build(p profile) []byte {
	t := &table{}
	// Type 0: BIOS (SMBIOS 3.1 length, with the extended ROM size).
	{
		b := &w{}
		b.u8(1)           // vendor
		b.u8(2)           // version
		b.u16(0xF000)     // starting segment
		b.u8(3)           // release date
		b.u8(0xFF)        // ROM size: see extended
		b.u64(0x0BC99880) // characteristics: PCI, upgradeable, shadowing, boot from CD, selectable boot, EDD, ACPI, USB legacy
		b.u8(0x03)        // extension 1: ACPI, USB legacy
		b.u8(0x0D)        // extension 2: BIOS boot spec, targeted content distribution, UEFI
		b.u8(2)           // BIOS major
		b.u8(1)           // BIOS minor
		b.u8(0xFF)        // EC major: none
		b.u8(0xFF)        // EC minor
		b.u16(32)         // extended ROM size: 32 MB
		t.add(0, b.Bytes(), p.biosVendor, p.biosVersion, p.biosDate)
	}
	// Type 1: System.
	{
		b := &w{}
		b.u8(1)
		b.u8(2)
		b.u8(3)
		b.u8(4)
		b.Write(p.uuid[:])
		b.u8(0x06) // wake-up: power switch
		b.u8(5)    // SKU
		b.u8(6)    // family
		t.add(1, b.Bytes(), p.sysMaker, p.sysProduct, p.sysVersion, p.sysSerial, p.sysSKU, p.sysFamily)
	}
	chassis := t.handle + 1
	// Type 2: Baseboard.
	{
		b := &w{}
		b.u8(1)
		b.u8(2)
		b.u8(3)
		b.u8(4)
		b.u8(0)    // asset tag: none
		b.u8(0x09) // hosting board, replaceable
		b.u8(0)    // location: none
		b.u16(chassis)
		b.u8(0x0A) // motherboard
		b.u8(0)
		t.add(2, b.Bytes(), p.boardMaker, p.boardProduct, p.boardVersion, p.boardSer)
	}
	// Type 3: Chassis, rack mount, 2U, two power cords.
	{
		strs := []string{p.chassisMaker, p.chassisSerial}
		at := byte(0) // asset tag: none, unless the profile has one
		if p.chassisAT != "" {
			strs, at = append(strs, p.chassisAT), 3
		}
		b := &w{}
		b.u8(1)
		b.u8(0x17) // rack mount chassis
		b.u8(0)    // version: none
		b.u8(2)
		b.u8(at)
		b.u8(0x03) // boot-up state: safe
		b.u8(0x03) // power supply state: safe
		b.u8(0x03) // thermal state: safe
		b.u8(0x03) // security: none
		b.u32(0)
		b.u8(2) // height in U
		b.u8(2) // power cords
		b.u8(0) // contained elements
		b.u8(3) // their record length
		b.u8(0) // SKU: none
		t.add(3, b.Bytes(), strs...)
	}
	// Type 4: Processors (SMBIOS 3.0 length).
	for _, c := range p.cpus {
		b := &w{}
		b.u8(1) // socket
		b.u8(0x03)
		b.u8(0xFE) // family: see family 2
		if c.populated {
			b.u8(2) // manufacturer
			b.u64(c.id)
			b.u8(3) // version
			b.u8(0x80 | 11)
		} else {
			b.u8(0)
			b.u64(0)
			b.u8(0)
			b.u8(0)
		}
		b.u16(c.extMHz)
		b.u16(c.maxMHz)
		b.u16(c.curMHz)
		if c.populated {
			b.u8(0x41) // populated, enabled
		} else {
			b.u8(0x00) // unpopulated
		}
		b.u8(0x01) // upgrade: other
		b.u16(0xFFFF)
		b.u16(0xFFFF)
		b.u16(0xFFFF)
		b.u8(0) // serial
		b.u8(0) // asset tag
		b.u8(0) // part number
		cores, threads := c.cores, c.threads
		b.u8(byte(min(cores, 0xFF)))
		b.u8(byte(min(cores, 0xFF)))
		b.u8(byte(min(threads, 0xFF)))
		b.u16(0x00FC) // 64-bit, multi-core, hardware thread, execute protection, virtualization, power control
		b.u16(c.family)
		b.u16(cores)
		b.u16(cores)
		b.u16(threads)
		if c.populated {
			t.add(4, b.Bytes(), c.socket, c.maker, c.version)
		} else {
			t.add(4, b.Bytes(), c.socket)
		}
	}
	// Type 16 and 17: memory arrays and their slots (SMBIOS 3.3 length of type 17).
	for _, slots := range p.dimms {
		arr := t.handle
		b := &w{}
		b.u8(0x03)        // system board
		b.u8(0x03)        // system memory
		b.u8(0x06)        // multi-bit ECC
		b.u32(0x80000000) // see extended
		b.u16(0xFFFE)
		b.u16(uint16(len(slots)))
		b.u64(p.maxCapacityBytes / uint64(len(p.dimms)))
		t.add(16, b.Bytes())
		for _, d := range slots {
			b := &w{}
			b.u16(arr)
			b.u16(0xFFFE)
			if d.sizeMB == 0 {
				b.u16(0xFFFF) // widths unknown for an empty slot
				b.u16(0xFFFF)
				b.u16(0)
			} else {
				b.u16(72)
				b.u16(64)
				if d.typ == 0x22 {
					// DDR5 modules are two 40-bit channels.
					b.Truncate(b.Len() - 4)
					b.u16(80)
					b.u16(64)
				}
				if d.sizeMB >= 0x7FFF {
					b.u16(0x7FFF)
				} else {
					b.u16(uint16(d.sizeMB))
				}
			}
			b.u8(0x09) // DIMM
			b.u8(0)
			b.u8(1) // locator
			b.u8(2) // bank
			if d.sizeMB == 0 {
				b.u8(0x02) // unknown
				b.u16(0x0004)
				b.u16(0)
				b.u8(0) // manufacturer
				b.u8(0) // serial
				b.u8(0) // asset tag
				b.u8(0) // part
				b.u8(0)
				b.u32(0)
				b.u16(0)
				b.u16(0)
				b.u16(0)
				b.u16(0)
				b.u8(0x02) // technology: unknown
				b.u16(0x0002)
				b.u8(0)
				b.u16(0)
				b.u16(0)
				b.u16(0)
				b.u16(0)
				b.u64(0)
				b.u64(0)
				b.u64(0)
				b.u64(0)
				b.u32(0)
				b.u32(0)
				t.add(17, b.Bytes(), d.locator, d.bank)
				continue
			}
			b.u8(d.typ)
			b.u16(0x2080) // synchronous, registered
			b.u16(d.speed)
			b.u8(3) // manufacturer
			b.u8(4) // serial
			b.u8(0) // asset tag
			b.u8(5) // part
			b.u8(d.rank)
			if d.sizeMB >= 0x7FFF {
				b.u32(d.sizeMB)
			} else {
				b.u32(0)
			}
			b.u16(d.configured)
			b.u16(d.mv)
			b.u16(d.mv)
			b.u16(d.mv)
			b.u8(0x03)    // technology: DRAM
			b.u16(0x0008) // operating mode: volatile memory
			b.u8(0)       // firmware version
			b.u16(d.makerID)
			b.u16(0)
			b.u16(0)
			b.u16(0)
			b.u64(0)                      // non-volatile size
			b.u64(uint64(d.sizeMB) << 20) // volatile size
			b.u64(0)                      // cache size
			b.u64(0)                      // logical size
			b.u32(0)                      // extended speed: see speed
			b.u32(0)                      // extended configured speed
			t.add(17, b.Bytes(), d.locator, d.bank, d.maker, d.serial, d.part)
		}
	}
	t.add(127, nil)
	body := t.buf.Bytes()

	// The SMBIOS 3 entry point, with the table at offset 32 as --dump-bin writes it.
	ep := make([]byte, 0x18)
	copy(ep, "_SM3_")
	ep[6] = 0x18
	ep[7] = 3
	ep[8] = p.smbiosMinor
	ep[9] = 0
	ep[10] = 1
	binary.LittleEndian.PutUint32(ep[0x0C:], uint32(len(body)))
	binary.LittleEndian.PutUint64(ep[0x10:], 32)
	var sum byte
	for _, c := range ep {
		sum += c
	}
	ep[5] = -sum
	out := make([]byte, 32, 32+len(body))
	copy(out, ep)
	return append(out, body...)
}

func main() {
	dir := os.Args[1]
	ddr4 := profile{
		smbiosMinor: 3,
		biosVendor:  "Dell Inc.", biosVersion: "2.19.1", biosDate: "03/07/2024",
		sysMaker: "Dell Inc.", sysProduct: "PowerEdge R740", sysVersion: "Not Specified", sysSerial: "EXMPL01",
		sysSKU: "SKU=0715;ModelName=PowerEdge R740", sysFamily: "PowerEdge",
		uuid:       [16]byte{0x4c, 0x4c, 0x45, 0x44, 0, 0x10, 0x20, 0x30, 0x80, 0x40, 0xa0, 0xc0, 0x4f, 0x4f, 0x4f, 0x01},
		boardMaker: "Dell Inc.", boardProduct: "06WXJT", boardVersion: "A01", boardSer: ".EXMPL01.CNEX00000000001.",
		chassisMaker: "Dell Inc.", chassisSerial: "EXMPL01", chassisAT: "",
		cpus: []cpu{
			{socket: "CPU1", maker: "Intel", version: "Intel(R) Xeon(R) Gold 6248R CPU @ 3.00GHz", family: 0xB3, id: 0xBFEBFBFF00050657, maxMHz: 4000, curMHz: 3000, extMHz: 100, cores: 24, threads: 48, populated: true},
			{socket: "CPU2", maker: "Intel", version: "Intel(R) Xeon(R) Gold 6248R CPU @ 3.00GHz", family: 0xB3, id: 0xBFEBFBFF00050657, maxMHz: 4000, curMHz: 3000, extMHz: 100, cores: 24, threads: 48, populated: true},
		},
		maxCapacityBytes: 3 << 40,
	}
	// 24 slots, A1-A12 on the first processor and B1-B12 on the second; 16 hold 32 GB RDIMMs.
	var slots []dimm
	for _, side := range []string{"A", "B"} {
		for i := 1; i <= 12; i++ {
			d := dimm{locator: fmt.Sprintf("%s%d", side, i), bank: "Not Specified"}
			if i <= 8 {
				d.sizeMB, d.typ, d.speed, d.configured = 32768, 0x1A, 3200, 2933
				d.maker, d.part, d.rank, d.mv, d.makerID = "00CE00B300CE", "M393A4K40DB3-CWE    ", 2, 1200, 0xCE80
				d.serial = fmt.Sprintf("0000%s%03d", side, i)
			}
			slots = append(slots, d)
		}
	}
	ddr4.dimms = [][]dimm{slots}

	ddr5 := profile{
		smbiosMinor: 5,
		biosVendor:  "American Megatrends International, LLC.", biosVersion: "1.8", biosDate: "11/20/2024",
		sysMaker: "Supermicro", sysProduct: "AS -2125HS-TNR", sysVersion: "0123456789", sysSerial: "S000000X0000001",
		sysSKU: "To be filled by O.E.M.", sysFamily: "Family",
		uuid:       [16]byte{0, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff},
		boardMaker: "Supermicro", boardProduct: "H13DSH", boardVersion: "1.01", boardSer: "OM000000000001",
		chassisMaker: "Supermicro", chassisSerial: "C000000X0000001", chassisAT: "To be filled by O.E.M.",
		cpus: []cpu{
			{socket: "CPU1", maker: "Advanced Micro Devices, Inc.", version: "AMD EPYC 9454 48-Core Processor", family: 0x6B, id: 0x178BFBFF00A10F11, maxMHz: 3800, curMHz: 2750, extMHz: 100, cores: 48, threads: 96, populated: true},
			{socket: "CPU2", maker: "Advanced Micro Devices, Inc.", version: "AMD EPYC 9454 48-Core Processor", family: 0x6B, id: 0x178BFBFF00A10F11, maxMHz: 3800, curMHz: 2750, extMHz: 100, cores: 48, threads: 96, populated: true},
		},
		maxCapacityBytes: 12 << 40,
	}
	// Two arrays of 12 slots, one per processor. The locators repeat between the processors, as
	// on boards that name the slot by channel only; the bank tells them apart. Two slots are
	// empty; one module is 96 GB, past what the 15-bit size field holds.
	for p, proc := range []string{"P0", "P1"} {
		var slots []dimm
		for ch := 0; ch < 12; ch++ {
			d := dimm{locator: "DIMM 0", bank: fmt.Sprintf("%s CHANNEL %c", proc, 'A'+ch)}
			if !(p == 1 && ch >= 10) {
				d.sizeMB, d.typ, d.speed, d.configured = 65536, 0x22, 4800, 4800
				d.maker, d.part, d.rank, d.mv, d.makerID = "SK Hynix", "HMCG94AEBRA109N", 2, 1100, 0xAD80
				d.serial = fmt.Sprintf("8%07X", p*16+ch)
				if p == 0 && ch == 0 {
					d.sizeMB, d.part = 98304, "HMCGM4MEBRB109N"
				}
			}
			slots = append(slots, d)
		}
		ddr5.dimms = append(ddr5.dimms, slots)
	}
	for name, p := range map[string]profile{"ddr4.bin": ddr4, "ddr5.bin": ddr5} {
		if err := os.WriteFile(filepath.Join(dir, name), build(p), 0o644); err != nil {
			panic(err)
		}
	}
}
