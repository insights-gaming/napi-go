# Callback lifetime regression

Run from the repository root using locally provisioned official Electron headers,
the matching runtime, Go, clang, nm and dlltool (no downloads). `dlltool` must be
GNU binutils' (for example from WinLibs): the runner uses its `-y` option to
build the delay-load import library, which `llvm-dlltool` does not support.

```powershell
& ./tests/lifetime/run-windows.ps1 -HeadersPath .test-deps/electron-39.6.1 -RuntimePath .test-deps/electron-runtime/electron.exe
```

The runner builds a real addon with `GOEXPERIMENT=cgocheck2`,
`-gcflags=all=-d=checkptr=2` and at most two compiler jobs, then runs Electron in
Node mode with V8 GC exposed. It needs a Go toolchain supporting `cgocheck2`;
production code still uses only Go 1.18-compatible APIs. Run the script in a
dedicated PowerShell process because it sets build environment variables.
Generated files and caches stay under `.test-tmp/lifetime`. The runner waits for
Electron and fails on its exit code (`electron.exe` is a GUI-subsystem program,
so PowerShell would not otherwise wait for it). If Electron is still running
after `-TimeoutSeconds` (default 300), for example because a threadsafe function
was left referenced, the runner kills it and fails.

The fixture covers threadsafe functions called from several goroutines while
their stacks grow and shrink under continuous GC, threadsafe-function creation
and call failure, an aborted threadsafe function with calls still queued,
100 callbacks per environment across Go and V8 collections, captured-object
reclamation, function creation and finalizer-registration failure, real async
creation failure, async execution/completion across GC, instance-data replacement
(including failed replacement), and three worker shutdowns with live callbacks.
Link-time wrappers inject function creation, finalizer registration,
instance-data replacement, threadsafe-function creation and threadsafe-function
call failures; successful calls use the real Node-API. Assertions check return
values, registration cleanup and reclamation of captured Go objects, including
after worker teardown.

Against the code before the threadsafe-function fix, the stress case fails with
`fatal error: invalid pointer found on stack` in roughly 4 of 10 runs, and the
call-failure and abort cases fail every time.

## Ownership contract

* Native callback data is an opaque integer token. Go holds it only as
  `uintptr_t`; C helpers and trampolines cast it to or from `void *`, so no Go
  pointer-typed variable, argument or cgo temporary ever holds one. (A small
  integer in a Go pointer slot is a fatal "invalid pointer found on stack" error
  when the runtime moves that goroutine's stack.) It is never dereferenced or
  treated as a Go-memory address. No C heap
  allocation or pinning is needed for these tokens.
* Each function owns a Go `runtime/cgo.Handle` containing its original callback
  map owner and ID. Go owns the map entry and callback closure. Node retains only
  the token until its function finalizer. That finalizer removes the entry and
  deletes the handle exactly once, without calling Node-API or looking up
  environment instance data. Thus instance-data replacement/finalizer ordering
  cannot invalidate the function's owner.
* Creation failure removes the entry and deletes the handle immediately. If
  finalizer registration fails, the unexposed function is discarded and the
  returned value is nil with the original Node-API failure status.
* Function creation/invocation follows the existing environment-thread contract.
  Map access remains locked. Node must not invoke a function after finalizing it.
  Normal environment shutdown invokes its finalizers; abrupt process termination
  relies on process reclamation, not on finalizers running.
* Async work retains its numeric map ID by value, not an address into Go memory.
  The existing instance map owns execute/complete closures; creation failure
  removes the entry. Existing successful-work ownership is unchanged: callers
  delete work only after execution/completion is quiescent, and must not replace
  instance data while work is active. Execute runs on a worker thread, complete
  on the environment thread. This correction does not redesign cancellation,
  async shutdown, or the existing worker-side instance-data lookup.
* Each threadsafe function owns two handles: its call-js context and its
  finalize data. Node passes both back to the finalizer, which deletes them.
  Each call owns a data handle, deleted after its call-js callback runs. If Node
  rejects a call, nothing is queued and the handle is deleted immediately; if
  creation fails, Node keeps neither handle and never finalizes, so both are
  deleted immediately. When a function is aborted, or its handles close during
  environment teardown with calls still queued, Node finalizes first, then
  drains those calls with a NULL env; they only delete their data handle and
  never read the already-deleted context or call user code.
* Instance-data handles use the same C token conversion. Failed registration
  releases the new handle and preserves the previous one; successful replacement
  deletes the previous handle because Node does not finalize overwritten data.
* Public signatures, exported Go structs, module version and minimum Go version
  are unchanged. The token format is internal to an addon build; rebuild consumers
  against the corrected immutable dependency revision. No persisted format exists.

Human native/FFI review remains required. These tests qualify the dependency's
Node-API boundary on Windows; they do not qualify the uploader or Capture package.
Consumer integration and packaged application checks remain separate gates.
