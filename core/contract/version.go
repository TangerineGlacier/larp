package contract

// ContractVersion is the version of the teammate-facing contracts in this package.
//
// It is sent in agent_start events and in the RPC ready line so that version mismatches
// are visible at runtime. It is bumped according to the contract-change policy in
// docs/SPRINT_PLAN.md §4 and recorded in CONTRACTS_CHANGELOG.md.
const ContractVersion = "0.1.0"
