# Native contract pricing

This directory contains benchmarks and measurements used to evaluate native
contract method prices.

## Content and format

- `management_test.go` contains ContractManagement benchmark generators.
- `neo_gas_test.go` contains NEP-17, GAS and NEO benchmark generators.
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

### NEO and GAS

`C = 2 * S * n`, where `n` is the number of contract `onNEP17Payment` callbacks,
including those triggered by GAS reward distributions. `C = 0` when no contract
callback is scheduled. `C` covers blocked-status and whitelist checks.

`W = fee.CheckWitnessPricePerRule * r`, where `r` is the number of evaluated
witness rules.

| Method | Fee model | Basis |
| --- | ---: | --- |
| `symbol` | `10372` | Measured processing cost: `10.373 NOPs`. |
| `decimals` | `9866` | Measured processing cost: `9.866 NOPs`. |
| `totalSupply` | `S` | Total supply lookup. |
| `balanceOf` | `S` | Account balance lookup. |
| GAS `transfer` | `3 * S + C` | Two balance lookups and one recipient contract lookup. |
| NEO `transfer` | `15 * S + C` | Account updates, voting state and GAS reward distribution; breakdown below. |
| NEO `unclaimedGas` | `3 * S` | Account state lookup, GAS-per-vote lookup and GAS-per-block history range query. |
| NEO `registerCandidate` | `0` | Retains the configured registration fee. |
| NEO `unregisterCandidate` | `W + 2 * S` | Witness check, candidate state lookup and GAS-per-vote accumulator deletion. |
| NEO `onNEP17Payment` | `32768000` | The incoming GAS payment covers the configured registration fee. |
| NEO `vote` | `W + 9 * S + C` | Witness check, candidate change and GAS reward distribution; breakdown below. |
| NEO `getCandidates` | `S` | Candidate range query. |
| NEO `getAllCandidates` | `S` | Candidate range query. |
| NEO `getCandidateVote` | `S` | Candidate state lookup. |
| NEO `getAccountState` | `S` | Account state lookup. |
| NEO `getCommittee` | `S` | Committee state lookup. |
| NEO `getCommitteeAddress` | `S` | Committee state lookup. |
| NEO `getNextBlockValidators` | `S` | Committee state lookup. |
| NEO `getGasPerBlock` | `S` | GAS-per-block history range query. |
| NEO `setGasPerBlock` | `2 * S` | Committee state lookup and GAS-per-block record update. |
| NEO `getRegisterPrice` | `S` | Registration fee lookup. |
| NEO `setRegisterPrice` | `2 * S` | Committee state lookup and registration fee update. |

The NEO transfer coefficient accounts for the following storage accesses:

| State accessed | Contribution |
| --- | ---: |
| NEO balances | `2 * S` |
| GAS-per-vote accumulators | `2 * S` |
| Candidate states | `2 * S` |
| Voter turnout | `S` |
| GAS-per-block history | `S` |
| Reward recipients' blocked status | `2 * S` |
| Reward recipients' GAS balances | `2 * S` |
| GAS total supply | `S` |
| Sender and recipient contract states | `2 * S` |

The NEO vote coefficient accounts for the following storage accesses:

| State accessed | Contribution |
| --- | ---: |
| Voter's NEO account | `S` |
| Old and new candidate states | `2 * S` |
| Old and new candidates' GAS-per-vote accumulators | `2 * S` |
| GAS-per-block history | `S` |
| Reward recipient's GAS balance | `S` |
| GAS total supply | `S` |
| Reward recipient's contract state | `S` |
