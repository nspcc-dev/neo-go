# Native contract pricing

This directory contains benchmarks and measurements used to evaluate native
contract method prices.

## Content and format

- `management_test.go` contains ContractManagement benchmark generators.
- `designate_test.go` contains RoleManagement benchmark generators.
- `bench_test.go` sets up native contract benchmark contexts.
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
| `nodecount` | Number of returned designated public keys. |
| `oldnodecount`, `newnodecount` | Number of public keys in the previous and new role assignments. |

Parameter sweeps vary one input at a time. `GetContract` also includes a case with
the maximum permission count and the largest NEF that fits the remaining size
limit. Results for the same method are written to a single CSV file. Static
measurements, such as `IsContract`, have only `nops`.

## Generating measurements

Set `generatePrices` in `prices_test.go` to `true` and run from the repository
root:

```bash
go test ./pkg/core/native/nativefee -run '^TestGenerateNativePriceCSV$' -count=1 -timeout=0
```

Restore `generatePrices` to `false` afterwards. The test intentionally fails its
final guard while generation is enabled. Results are written directly to
`benchmark_results/<contract>/<method>.csv`.

## Pricing rationale

Prices apply from Iara. CPU coefficients use ×1000 NOP precision.

- `S = fee.DiskAccess`.
- `L = S` for non-native or missing contracts; `L = 0` for existing native contracts.

### ContractManagement

| Method | Fee model | Basis |
| --- | ---: | --- |
| `getContract` | `3093983 + L` | Maximum measured conversion cost: `3093.982448 NOPs`, rounded up. |
| `getContractById` | `3093983 + S + L` | `getContract` plus an ID-to-hash lookup; `L` is charged only if the ID exists. |
| `hasMethod` | `520000 + L` | `480 NOPs` for name processing plus `40 NOPs` for ABI lookup, rounded up from separate measurements. |
| `isContract` | `2486 + L` | Measured processing cost: `2.485471 NOPs`, rounded up. |
| `getMinimumDeploymentFee` | `S` | One storage read. |
| `setMinimumDeploymentFee` | `2 * S` | Committee state lookup and deployment fee update. |
| `getContractHashes` | `S` | Range query and iterator initialization, consistent with `System.Storage.Find`. |
| `deploy` | `0` | Retains `max(minimumDeploymentFee, storagePrice * inputSize)`. Default minimum: `10 GAS`. |
| `update` | `0` | Retains `storagePrice * inputSize`, covering measured validation costs at default Policy settings. |
| `destroy` | `S + 1000000 * N` | Base cleanup fee plus `1000 NOPs` per deleted contract storage item. |

`inputSize` is the combined byte length of the supplied NEF and manifest.

`N` is the number of storage items deleted from the contract's storage. The
per-item fee charges for cleanup work even if execution later faults and the
deletions are rolled back.

### RoleManagement

| Method | Fee model | Basis |
| --- | ---: | --- |
| `getDesignatedByRole` | `2 * S + K * N` | Current block index lookup, designation range query, and public key processing. |
| `designateAsRole` | `4 * S + K * (Nnew + Nold)` | Committee lookup, new designation read/update, current block index lookup, old designation range query, and public key processing. |

`N` is the number of returned keys; `Nnew` and `Nold` are the numbers of keys in
the new and previous assignments.

`K = 887355` (`887.355 NOPs`): the arithmetic mean of the fitted coefficients
`925058` for returned keys, `848194` for old keys, and `888811` for new keys,
rounded up. The coefficients are fitted from `GetDesignatedByRole.csv` and
`DesignateAsRole.csv` using `models.ipynb`.
