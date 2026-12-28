# Roadmap for neo-go

This defines approximate plan of neo-go releases and key features planned for
them. Things can change if there is a need to push a bugfix or some critical
functionality.

## Versions 0.7X.Y (as needed)
* Neo 2.0 support (bug fixes, minor functionality additions)

## Version 0.126.0 (~Feb 2027)
 * Iara hardfork finalization
 * protocol updates
 * bug fixes

## Version 1.0 (2027, TBD)
 * stable version

# Deprecated functionality

As the node and the protocol evolve some external APIs can change. Usually we
try keeping backwards compatibility for some time (like half a year) unless
it's impossible to do for some reason. But eventually old
APIs/commands/configurations will be removed and here is a list of scheduled
breaking changes. Consider changing your code/scripts/configurations if you're
using anything mentioned here.

## Candidate registration via `registerCandidate` method of native NeoToken contract

The original way of Neo candidate registration via `wallet candidate register` CLI
command using `registerCandidate` method of native NeoToken contract is deprecated
and has been superseded by the GAS transfer approach. Deprecated candidate
registration way via `registerCandidate` method call is supported via
`--useRegisterCall` flag.

Removal of `registerCandidate`–based support of candidate registration will be
done once `registerCandidate` method is officially deprecated and removed from
the NeoToken manifest with the subsequent hardfork.

## Contract fee whitelist wrappers

Contract fee whitelists have been removed and the `setWhitelistFeeContract`,
`removeWhitelistFeeContract`, and `getWhitelistFeeContracts` methods along with
the `WhitelistFeeChanged` event are removed from the native Policy contract
manifest starting from the Iara hardfork. The corresponding Go wrappers in
`pkg/rpcclient/policy` and `pkg/interop/native/policy` are deprecated and will
be removed in a post-Iara release.
