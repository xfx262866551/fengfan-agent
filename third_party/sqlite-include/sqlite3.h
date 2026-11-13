/*
 * sqlite3.h shim for the sqlite-vec cgo binding on toolchains without a
 * system libsqlite3 header (mingw-w64 builds). WeKnora already compiles the
 * full SQLite amalgamation via mattn/go-sqlite3 (build tag sqlite_fts5), so
 * the symbols sqlite-vec declares are provided at link time by that package;
 * this shim only routes the #include to the amalgamation header shipped in
 * the mattn module (add -I<mattn module dir> to CGO_CFLAGS).
 *
 * Keep -I<this dir> FIRST in CGO_CFLAGS. See design.md 4.4 / runbook.
 */
#include <sqlite3-binding.h>
