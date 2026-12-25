# Native contract pricing

This directory contains benchmarks and measurements used to evaluate native
contract method prices.

## Content and format

- `management_test.go` contains ContractManagement benchmark generators.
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
- `C = 2 * S` when the recipient contract's `onNEP17Payment` is invoked; `C = 0`
  otherwise. It covers the recipient's block record and whitelist entry lookups.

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

### Policy

| Method | Fee model | Basis |
| --- | ---: | --- |
| `blockAccount` | `10 * S + C` | Committee authorization, account blocking, vote revocation and GAS reward distribution; breakdown below. |
| `unblockAccount` | `2 * S` | Committee lookup and block record lookup. |
| `removeWhitelistFeeContract` | `3 * S` | Committee, contract state and whitelist entry lookups. |
| `recoverFund` | `6 * S` | Committee authorization, recovery eligibility and token call checks; breakdown below. |
| `activateHardfork` | `2 * S` | Committee lookup and hardfork schedule access. |

#### blockAccount

The base fee covers the maximum path: a voting account with a non-zero GAS
reward.

| State | Cost |
| --- | ---: |
| Committee | `S` |
| Account block record | `S` |
| NEO account state | `S` |
| Voter turnout | `S` |
| GAS-per-block history | `S` |
| Candidate GAS-per-vote | `S` |
| Candidate state | `S` |
| Treasury GAS balance | `S` |
| GAS total supply | `S` |
| Treasury contract state | `S` |

#### recoverFund

The base fee covers the path with a positive token balance and calls to both
`balanceOf` and `transfer`.

| State | Cost |
| --- | ---: |
| Committee | `S` |
| Account block record and blocking timestamp | `S` |
| Token contract state | `S` |
| Token contract block record | `S` |
| Token whitelist entry for `balanceOf` | `S` |
| Token whitelist entry for `transfer` | `S` |

#### activateHardfork

The fee includes `S` for the committee lookup and `S` for the target hardfork
lookup/update and the schedule scan combined. This assumes that the small set of
hardfork records lies close together in storage under its dedicated prefix.
