package infra

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

/*
MarshalOrderlyBody is the unified JSON serialization exit point for upstream Gateway requests.

By enforcing deterministic serialization strategies, it mitigates potential disruptions to
upstream Prompt Caching reuse caused by Go's randomized map iteration order and inconsistent
key ordering within raw JSON payloads.

Serialization Strategies:

 1. json.Deterministic(true)
    Ensures deterministic serialization for Go maps, including nested maps.

 2. jsontext.ReorderRawObjects(true)
    Recursively reorders object keys within raw JSON payloads according to the
    RFC 8785 object member sorting rules.

These strategies preserve the element order of JSON arrays and the original business semantics
of the JSON data, without interfering with provider-specific protocol conversions or intermediate
state processing.

This function is intended exclusively for serializing the final upstream request body, avoiding
redundant sorting overhead during intermediate transformations.

Benchmark (2026-12-08):

	CPU: Intel Core i7-13700KF
	OS: Windows amd64
	Go: 1.27
	Sample: ~128 KB OpenAPI v3 JSON document
	Command: go test -bench='.' -benchmem -count=5
	Results: Median of 5 runs, measured in μs/op

	Data Structure            Default    Deterministic    RawOrder    Both
	map[string]any            121.419          163.728     121.329    164.447
	jsontext.Value             96.582           96.190     254.504    255.249
	map[string]jsontext.Value  96.634           97.150     256.351    254.870

	Additional Latency Overhead (Both Strategies Combined):
	  map[string]any             +43.028 μs  (+35.4%)
	  jsontext.Value            +158.667 μs (+164.3%)
	  map[string]jsontext.Value +158.236 μs (+163.7%)

Conclusion:

	Deterministic serialization introduces measurable CPU time and memory allocation overhead,
	primarily driven by the recursive reordering of raw JSON objects.

	However, even with this structurally complex OpenAPI document, the maximum additional
	overhead of enabling both strategies is under 0.16 ms. Relative to Gateway network I/O
	and upstream model inference latency, this cost is well within acceptable bounds for
	the current workload.

	Accordingly, a unified deterministic serialization exit point is adopted, trading negligible
	local compute overhead for upstream cache prefix stability and potential cache hit gains.

	Actual improvements in cache hit rates still require validation against upstream requests.
	This benchmark reflects only the tested sample and runtime environment and does not serve as
	a performance guarantee across all payload sizes and concurrency levels.

Scope & Disclaimer:

	This function handles only deterministic serialization at the Gateway's upstream egress.
	It does not enforce client input ordering, data structuring, or conversation history assembly.
	Cache prefix mismatches resulting from changes in client inputs fall outside the scope of
	this function.
*/
func MarshalOrderlyBody(schema any) ([]byte, error) {
	return json.Marshal(
		schema,
		json.Deterministic(true),
		jsontext.ReorderRawObjects(true),
	)
}
