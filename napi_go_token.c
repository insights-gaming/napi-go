#include "_cgo_export.h"
#include "napi_go_token.h"

// Trampolines with Node-API's void* signatures. Each casts its token to
// uintptr_t before calling the Go export.

static void napiGoDeleteInstanceData(
	napi_env env,
	void *finalize_data,
	void *finalize_hint
) {
	DeleteInstanceData(env, (uintptr_t)finalize_data);
}

// napi_add_finalizer takes a basic finalizer, whose env is const under
// NAPI_EXPERIMENTAL. DeleteCallbackData never calls Node-API with it.
static void napiGoDeleteCallbackData(
	node_api_basic_env env,
	void *finalize_data,
	void *finalize_hint
) {
	DeleteCallbackData((napi_env)env, (uintptr_t)finalize_data);
}

static void napiGoAsyncExecute(napi_env env, void *data) {
	ExecuteAsyncExecuteCallback(env, (uintptr_t)data);
}

static void napiGoAsyncComplete(
	napi_env env,
	napi_status status,
	void *data
) {
	ExecuteAsyncCompleteCallback(env, status, (uintptr_t)data);
}

static void napiGoTsfnCallJs(
	napi_env env,
	napi_value js_callback,
	void *context,
	void *data
) {
	napiCallWrappedTsfnCallJsFn(
		env,
		js_callback,
		(uintptr_t)context,
		(uintptr_t)data
	);
}

static void napiGoTsfnFinalize(
	napi_env env,
	void *finalize_data,
	void *finalize_hint
) {
	napiCallWrappedFinalizeFn(
		env,
		(uintptr_t)finalize_data,
		(uintptr_t)finalize_hint
	);
}

// Helpers called from Go. Tokens cross the boundary only as uintptr_t.

napi_status napiGoGetCallbackToken(
	napi_env env,
	napi_callback_info info,
	uintptr_t *token
) {
	size_t argc = 0;
	void *data = NULL;
	napi_status status = napi_get_cb_info(env, info, &argc, NULL, NULL, &data);
	*token = (uintptr_t)data;
	return status;
}

napi_status napiGoGetInstanceToken(napi_env env, uintptr_t *token) {
	void *data = NULL;
	napi_status status = napi_get_instance_data(env, &data);
	*token = (uintptr_t)data;
	return status;
}

napi_status napiGoSetInstanceToken(napi_env env, uintptr_t token) {
	return napi_set_instance_data(
		env,
		(void *)token,
		napiGoDeleteInstanceData,
		NULL
	);
}

napi_status napiGoCreateFunction(
	napi_env env,
	const char *name,
	size_t length,
	uintptr_t token,
	napi_value *result
) {
	return napi_create_function(
		env,
		name,
		length,
		ExecuteCallback,
		(void *)token,
		result
	);
}

napi_status napiGoAddCallbackFinalizer(
	napi_env env,
	napi_value value,
	uintptr_t token
) {
	return napi_add_finalizer(
		env,
		value,
		(void *)token,
		napiGoDeleteCallbackData,
		NULL,
		NULL
	);
}

napi_status napiGoCreateAsyncWork(
	napi_env env,
	napi_value async_resource,
	napi_value async_resource_name,
	uintptr_t id,
	napi_async_work *result
) {
	return napi_create_async_work(
		env,
		async_resource,
		async_resource_name,
		napiGoAsyncExecute,
		napiGoAsyncComplete,
		(void *)id,
		result
	);
}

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
) {
	return napi_create_threadsafe_function(
		env,
		func,
		async_resource,
		async_resource_name,
		max_queue_size,
		initial_thread_count,
		(void *)finalize_data,
		napiGoTsfnFinalize,
		(void *)context,
		napiGoTsfnCallJs,
		result
	);
}

napi_status napiGoCallTsfn(
	napi_threadsafe_function func,
	uintptr_t data,
	napi_threadsafe_function_call_mode mode
) {
	return napi_call_threadsafe_function(func, (void *)data, mode);
}
