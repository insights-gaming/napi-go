#ifndef NAPI_GO_TOKEN_H
#define NAPI_GO_TOKEN_H

#include <stddef.h>
#include <stdint.h>
#include <node/node_api.h>

// Tokens (cgo handles and map IDs) are integers, never addresses of Go memory.
// Go keeps them as uintptr_t and only these C helpers cast them to or from
// void*. A token held in a Go pointer-typed slot, even a cgo temporary, is a
// fatal "invalid pointer found on stack" error when the runtime moves the
// stack.
//
// The helpers live in napi_go_token.c: C code that calls Go exports cannot
// sit in the preamble of a file with //export on Windows.

napi_status napiGoGetCallbackToken(
	napi_env env,
	napi_callback_info info,
	uintptr_t *token
);

napi_status napiGoGetInstanceToken(napi_env env, uintptr_t *token);

napi_status napiGoSetInstanceToken(napi_env env, uintptr_t token);

napi_status napiGoCreateFunction(
	napi_env env,
	const char *name,
	size_t length,
	uintptr_t token,
	napi_value *result
);

napi_status napiGoAddCallbackFinalizer(
	napi_env env,
	napi_value value,
	uintptr_t token
);

napi_status napiGoCreateAsyncWork(
	napi_env env,
	napi_value async_resource,
	napi_value async_resource_name,
	uintptr_t id,
	napi_async_work *result
);

napi_status napiGoCreateTsfn(
	napi_env env,
	napi_value func,
	napi_value async_resource,
	napi_value async_resource_name,
	size_t max_queue_size,
	size_t initial_thread_count,
	uintptr_t finalize_data,
	uintptr_t context,
	napi_threadsafe_function *result
);

napi_status napiGoCallTsfn(
	napi_threadsafe_function func,
	uintptr_t data,
	napi_threadsafe_function_call_mode mode
);

#endif
