#!/bin/sh
# Run after changing ThreadKite.ico. Go selects these checked-in COFF resources
# by target OS and CPU, so normal builds do not require a Windows SDK or LLVM.
set -eu
cd "$(dirname "$0")/.."
mkdir -p .local
out=$(mktemp -d "$PWD/.local/icons.XXXXXXXX")
trap 'case "$out" in "$PWD"/.local/icons.*) rm -rf -- "$out";; esac' EXIT
cp brand/threadkite/ThreadKite.ico "$out/"
cat > "$out/brand.rc" <<'RC'
1 ICON "ThreadKite.ico"
1 VERSIONINFO
FILETYPE 1
BEGIN
  BLOCK "StringFileInfo"
  BEGIN
    BLOCK "040904B0"
    BEGIN
      VALUE "FileDescription", "ThreadKite\0"
      VALUE "ProductName", "ThreadKite\0"
      VALUE "OriginalFilename", "threadline.exe\0"
    END
  END
  BLOCK "VarFileInfo"
  BEGIN
    VALUE "Translation", 0x409, 1200
  END
END
RC
(
  cd "$out"
  llvm-rc /FO brand.res brand.rc
  llvm-cvtres /MACHINE:X64 /TIMESTAMP:0 /OUT:brand_windows_amd64.syso brand.res
  llvm-cvtres /MACHINE:ARM64 /TIMESTAMP:0 /OUT:brand_windows_arm64.syso brand.res
)
cp "$out"/brand_windows_*.syso cmd/threadline/
