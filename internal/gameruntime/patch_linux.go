package gameruntime

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/liteldev/LeviLauncher/internal/fsx"
)

// patchProtonForMinecraft applies two binary patches to a managed Proton
// build that keep Minecraft GDK 1.26+ from aborting under Wine. They follow
// BedrockOnLinux (github.com/Wyze3306/BedrockOnLinux, MIT, bol/proton.py):
//
//  1. combase.RoOriginateErrorW becomes `xor eax,eax; ret`: Wine's version
//     aborts at the package-identity check the game triggers.
//  2. ntdll's shared "unimplemented function" funnels return
//     STATUS_NOT_IMPLEMENTED instead of raising an exception, so the unwired
//     NtQueryWnfStateData that GameInput calls no longer kills the game.
//
// Both are idempotent. A build that already fixes them is left as it is.
func patchProtonForMinecraft(root string) error {
	dir := filepath.Join(root, "files/lib/wine/x86_64-windows")
	return errors.Join(
		patchRoOriginateError(filepath.Join(dir, "combase.dll")),
		patchNtdllStubs(filepath.Join(dir, "ntdll.dll")),
	)
}

type peImage struct {
	data []byte
	file *pe.File
}

func readPE(path string) (*peImage, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	file, err := pe.NewFile(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return &peImage{data, file}, nil
}

func (img *peImage) offset(rva uint32) (int, bool) {
	for _, s := range img.file.Sections {
		size := s.VirtualSize
		if s.Size > size {
			size = s.Size
		}
		if rva >= s.VirtualAddress && rva < s.VirtualAddress+size {
			off := int(rva - s.VirtualAddress + s.Offset)
			return off, off >= 0 && off < len(img.data)
		}
	}
	return 0, false
}

func (img *peImage) rvaOf(off int) (uint32, bool) {
	for _, s := range img.file.Sections {
		if off >= int(s.Offset) && off < int(s.Offset+s.Size) {
			return uint32(off) - s.Offset + s.VirtualAddress, true
		}
	}
	return 0, false
}

// exportRVA returns the RVA of a named export.
func (img *peImage) exportRVA(name string) (uint32, bool) {
	oh, ok := img.file.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || len(oh.DataDirectory) == 0 || oh.DataDirectory[0].VirtualAddress == 0 {
		return 0, false
	}
	dir, ok := img.offset(oh.DataDirectory[0].VirtualAddress)
	if !ok || dir+40 > len(img.data) {
		return 0, false
	}
	u32 := func(off int) uint32 {
		if off < 0 || off+4 > len(img.data) {
			return 0
		}
		return binary.LittleEndian.Uint32(img.data[off:])
	}
	count := int(u32(dir + 24))
	functions, _ := img.offset(u32(dir + 28))
	names, _ := img.offset(u32(dir + 32))
	ordinals, _ := img.offset(u32(dir + 36))
	for i := 0; i < count; i++ {
		nameOff, ok := img.offset(u32(names + 4*i))
		if !ok {
			continue
		}
		end := bytes.IndexByte(img.data[nameOff:], 0)
		if end < 0 || string(img.data[nameOff:nameOff+end]) != name {
			continue
		}
		if ordinals+2*i+2 > len(img.data) {
			return 0, false
		}
		ordinal := int(binary.LittleEndian.Uint16(img.data[ordinals+2*i:]))
		return u32(functions + 4*ordinal), true
	}
	return 0, false
}

// writePatched keeps one backup of the original next to the file.
func writePatched(path string, data []byte) error {
	backup := path + ".levi-orig"
	if _, err := os.Stat(backup); os.IsNotExist(err) {
		original, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := fsx.WriteFileAtomic(backup, original, 0o644); err != nil {
			return err
		}
	}
	return fsx.WriteFileAtomic(path, data, 0o644)
}

func patchRoOriginateError(path string) error {
	img, err := readPE(path)
	if err != nil {
		return err
	}
	rva, ok := img.exportRVA("RoOriginateErrorW")
	if !ok {
		return errors.New("combase.dll: RoOriginateErrorW not exported")
	}
	off, ok := img.offset(rva)
	if !ok || off+4 > len(img.data) {
		return errors.New("combase.dll: RoOriginateErrorW outside the image")
	}
	stub := []byte{0x31, 0xc0, 0xc3, 0x90} // xor eax,eax; ret; nop
	prologue := img.data[off : off+4]
	if bytes.Equal(prologue, stub) {
		return nil
	}
	// Only replace a `sub rsp, imm8` prologue (48 83 ec xx), whose size
	// varies between builds; anything else is an unknown layout.
	if prologue[0] != 0x48 || prologue[1] != 0x83 || prologue[2] != 0xec {
		return fmt.Errorf("combase.dll: unexpected RoOriginateErrorW prologue % x", prologue)
	}
	patched := bytes.Clone(img.data)
	copy(patched[off:], stub)
	return writePatched(path, patched)
}

func patchNtdllStubs(path string) error {
	img, err := readPE(path)
	if err != nil {
		return err
	}
	signature := []byte{0x55, 0x53, 0x48, 0x81, 0xec, 0xc8, 0x00, 0x00, 0x00, 0x48, 0x8d, 0xac, 0x24, 0xc0, 0x00, 0x00, 0x00}
	replacement := []byte{0xb8, 0x02, 0x00, 0x00, 0xc0, 0xc3, 0x90, 0x90} // mov eax,STATUS_NOT_IMPLEMENTED; ret
	raise, haveRaise := img.exportRVA("RtlRaiseException")
	var funnels []int
	if haveRaise {
		for i := bytes.Index(img.data, signature); i >= 0; {
			window := img.data[i:min(i+0x90, len(img.data))]
			if j := bytes.Index(window, []byte{0x48, 0x89, 0xd9, 0xe8}); j >= 0 {
				call := i + j + 3
				if call+7 <= len(img.data) {
					rel := int32(binary.LittleEndian.Uint32(img.data[call+1:]))
					if callRVA, ok := img.rvaOf(call); ok &&
						uint32(int64(callRVA)+5+int64(rel)) == raise &&
						img.data[call+5] == 0xeb && img.data[call+6] == 0xf6 {
						funnels = append(funnels, i)
					}
				}
			}
			next := bytes.Index(img.data[i+1:], signature)
			if next < 0 {
				break
			}
			i += 1 + next
		}
	}
	if len(funnels) > 0 {
		patched := bytes.Clone(img.data)
		for _, at := range funnels {
			copy(patched[at:], replacement)
		}
		return writePatched(path, patched)
	}
	if bytes.Contains(img.data, append(bytes.Clone(replacement), 0x00, 0x48, 0x8d, 0xac, 0x24, 0xc0, 0x00, 0x00, 0x00)) {
		return nil // already patched
	}
	// Current WineGDK builds return STATUS_NOT_IMPLEMENTED from
	// NtQueryWnfStateData directly and have no funnel to patch.
	if rva, ok := img.exportRVA("NtQueryWnfStateData"); ok {
		if off, ok := img.offset(rva); ok {
			body := img.data[off:min(off+0x100, len(img.data))]
			guarded := []byte{0x48, 0x85, 0xdb, 0x74, 0x06, 0xc7, 0x03, 0x00, 0x00, 0x00, 0x00, 0xb8, 0x02, 0x00, 0x00, 0xc0, 0x48, 0x83, 0xc4, 0x50, 0x5b, 0xc3}
			if bytes.HasPrefix(body, replacement[:6]) || bytes.Contains(body, guarded) {
				return nil
			}
		}
	}
	return errors.New("ntdll.dll: no unimplemented-function funnel found (unknown Proton layout)")
}
