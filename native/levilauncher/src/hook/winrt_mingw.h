// SPDX-License-Identifier: GPL-3.0-only
// Fills gaps in mingw-w64's WinRT headers so the loader cross-builds on Linux.
// Include in place of <windows.storage.h>.
#pragma once
#ifdef __MINGW32__

// mingw-w64 specialises IReference<> for both BYTE and boolean, which are the
// same type (unsigned char) there; skip the second, identical definition.
#ifndef ____FIReference_1_boolean_INTERFACE_DEFINED__
#define ____FIReference_1_boolean_INTERFACE_DEFINED__
#endif

#include <asyncinfo.h>
#include <windows.storage.h>

// mingw-w64 only forward-declares IStorageFolderStatics.
#ifndef ____x_ABI_CWindows_CStorage_CIStorageFolderStatics_INTERFACE_DEFINED__
#define ____x_ABI_CWindows_CStorage_CIStorageFolderStatics_INTERFACE_DEFINED__
namespace ABI::Windows::Storage {
MIDL_INTERFACE("08f327ff-85d5-48b9-aee9-28511e339f9f")
IStorageFolderStatics : public IInspectable {
  virtual HRESULT STDMETHODCALLTYPE GetFolderFromPathAsync(
      HSTRING path, ABI::Windows::Foundation::IAsyncOperation<StorageFolder *> **operation) = 0;
};
} // namespace ABI::Windows::Storage
__CRT_UUID_DECL(ABI::Windows::Storage::IStorageFolderStatics, 0x08f327ff, 0x85d5, 0x48b9, 0xae,
                0xe9, 0x28, 0x51, 0x1e, 0x33, 0x9f, 0x9f)
#endif

// mingw-w64 declares IAsyncInfo and AsyncStatus in the global namespace.
namespace ABI::Windows::Foundation {
using ::IAsyncInfo;
using AsyncStatus = ::AsyncStatus;
} // namespace ABI::Windows::Foundation

#else
#include <windows.storage.h>
#endif
