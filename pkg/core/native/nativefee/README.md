# Native contract pricing measurements

This directory contains benchmarks and measurements used to evaluate native
contract method prices.

## Content and format

- `management_test.go` contains ContractManagement benchmark generators.
- `neo_gas_test.go` contains NEP-17, GAS and NEO benchmark generators.
- `bench_test.go` provides shared measurement and test context setup functions.
- `prices_test.go` measures the NOP baseline and writes the generated CSV files.
- `benchmark_results/<contract>/<method>.csv` contains measurements for one
  method, e.g. `benchmark_results/ContractManagement/GetContract.csv`.

Each CSV has a header row. Its last column, `nops`, is the time of one operation
divided by the NOP execution time. Other columns describe the measured parameters:

| Column | Meaning |
| --- | --- |
| `nefsize` | Serialized NEF size in bytes. |
| `refsdelta` | Change in the VM reference counter. |
| `methodnamelen` | Input method name length, or total permission method name length, in bytes. |
| `tokenscount` | Number of NEF method tokens. |
| `scriptlen` | NEF script length in bytes. |
| `manifestsize` | Serialized JSON manifest size in bytes, varied through its name length. |
| `groupcount`, `permissioncount`, `standardcount`, `trustcount` | Corresponding manifest entries. |
| `methodcount`, `eventcount`, `paramcount` | ABI methods, events, or method parameters. |

Each benchmark varies one input parameter. Results from all benchmarks for the
same method are written to a single CSV file. Static measurements, such as
`IsContract`, have only `nops`.

## Generating measurements

Set `generatePrices` in `prices_test.go` to `true` and run from the repository
root:

```bash
go test ./pkg/core/native/nativefee -run '^TestGenerateNativePriceCSV$' -count=1 -timeout=0
```

Restore `generatePrices` to `false` afterwards. The test intentionally fails its
final guard while generation is enabled. Results are written directly to
`benchmark_results/<contract>/<method>.csv`.

## Checking cold GAS transfers

The GAS transfer fixture creates 262144 wallet accounts, funds each with 2 GAS
through batched transfers, and uses the smallest and largest ScriptHash as sender
and recipient. A diagnostic uses the same fixture and wraps the underlying store
to log each `Get`, page-cache and PTE residency, and major/minor faults:

```bash
go test ./pkg/core/native/nativefee -run '^TestGASTransferPageCache$' -v -count=1 -args -trace-bolt-cache
```

Run on Linux with `TMPDIR` on a disk-backed filesystem, rather than `tmpfs`.
The diagnostic drops the cache once before the transfer, keeping the first four
OS file pages warm, and requires a major fault in each balance lookup. Logging
is excluded from benchmark measurements.
