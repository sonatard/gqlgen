# Zero-codegen experiment

Build the same execution tables as table mode from SDL, Go models and typed
resolver registrations at startup. Keep the experiment scoped to queries
returning lists of objects with scalar fields. Compare response bytes and
request costs with table mode, excluding schema construction. Check whether
additional allocations grow with the list length.
