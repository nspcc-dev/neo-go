# Native contract pricing

This directory contains benchmarks and measurements used to evaluate native
contract method prices.

## Content and format

- `management_test.go` contains ContractManagement benchmark generators.
- `crypto_test.go` contains CryptoLib benchmark generators.
- `bench_test.go` sets up native contract benchmark contexts.
- `prices_test.go` measures the NOP baseline and writes the generated CSV files.
- `benchmark_results/<contract>/<method>.csv` contains measurements for one
  method, e.g. `benchmark_results/ContractManagement/GetContract.csv`.

Each CSV has a header row. Its last column, `nops`, is the time of one operation
divided by the NOP execution time. Other columns describe the measured parameters:

| Column | Meaning |
| --- | --- |
| `datalen` | Input data length in bytes. |
| `iscompact` | Recovery signature format: `true` for compact EIP-2098 (64 bytes), `false` for expanded (65 bytes). |
| `curvehash` | ECDSA curve/hash combination: `Secp256r1Sha256`, `Secp256k1Sha256`, `Secp256r1Keccak256`, or `Secp256k1Keccak256`. |
| `pointtype` | BLS element type: `G1Affine`, `G1Jac`, `G2Affine`, `G2Jac`, or `GT`; deserialization uses only `G1Affine`, `G2Affine`, and `GT`. |
| `pointtypes` | Types of the first and second BLS arguments, separated by `/`. |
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

### CryptoLib

| Method | Fee model | Basis |
| --- | ---: | --- |
| `sha256` | `2492 + 12 * N` | SHA-256 processing cost. |
| `ripemd160` | `7105 + 78 * N` | RIPEMD-160 processing cost. |
| `murmur32` | `831 + 7 * N` | MurmurHash3 processing cost. |
| `keccak256` | `8700 + 52 * N` | Keccak-256 processing cost. |
| `bls12381Serialize` | `70040` | Maximum measured serialization cost across point types: `70.040135 NOPs` for `G2Jac`, rounded up. |
| `bls12381Deserialize` (`G1Affine`) | `1236305` | Measured deserialization cost: `1236.304574 NOPs`. |
| `bls12381Deserialize` (`G2Affine`) | `1798068` | Measured deserialization cost: `1798.068431 NOPs`. |
| `bls12381Deserialize` (`GT`) | `13531` | Measured deserialization cost: `13.531474 NOPs`. |
| `bls12381Equal` | `16767` | Maximum measured comparison cost across point types: `16.766786 NOPs` for `G2Jac`, rounded up. |
| `bls12381Add` | `53973` | Maximum measured addition cost across point types: `53.972876 NOPs` for `GT/GT`, rounded up. |
| `bls12381Mul` (`G1Affine`, `G1Jac`) | `1304815` | Maximum measured G1 multiplication cost: `1304.814494 NOPs` for `G1Affine`, rounded up. |
| `bls12381Mul` (`G2Affine`, `G2Jac`) | `2277354` | Maximum measured G2 multiplication cost: `2277.353690 NOPs` for `G2Jac`, rounded up. |
| `bls12381Mul` (`GT`) | `13653433` | Measured multiplication cost: `13653.432491 NOPs`, rounded up. |
| `bls12381Pairing` | `13266157` | Maximum measured pairing cost across point types: `13266.156886 NOPs` for `G1Affine/G2Affine`, rounded up. |
| `verifyWithECDsa` (`Secp256r1Sha256`) | `1535527 + 12 * N` | Measured ECDSA base cost plus SHA-256 per-byte cost. |
| `verifyWithECDsa` (`Secp256k1Sha256`) | `3537508 + 12 * N` | Measured ECDSA base cost plus SHA-256 per-byte cost. |
| `verifyWithECDsa` (`Secp256r1Keccak256`) | `1538478 + 52 * N` | Measured ECDSA base cost plus Keccak-256 per-byte cost. |
| `verifyWithECDsa` (`Secp256k1Keccak256`) | `3480015 + 52 * N` | Measured ECDSA base cost plus Keccak-256 per-byte cost. |
| `verifyWithEd25519` | `1130698 + 28 * N` | Fitted Ed25519 verification cost, including SHA-512 processing of the message. |
| `recoverSecp256K1` | `3189472` | Maximum measured recovery cost across signature formats: `3189.471245 NOPs` for the expanded format, rounded up. |

`N` is the byte length of the `data` argument for `sha256`, `ripemd160`,
`murmur32` and `keccak256`, or the `message` argument for `verifyWithECDsa`
and `verifyWithEd25519`.

`verifyWithECDsa` uses the fitted base coefficients from `models.ipynb` and reuses
the per-byte coefficients of `sha256` and `keccak256`.
