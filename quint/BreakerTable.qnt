// Code generated from the Go transition table. DO NOT EDIT.
// Regenerate: S3RP_QUINT_UPDATE=1 go test ./s3gw -run TestBreakerTable
module BreakerTable {
  pure val BreakerSteps = Set(
    { from: "closed", event: "allow-early", to: "closed", admit: true, count: false, stamp: false },
    { from: "closed", event: "allow-due", to: "closed", admit: true, count: false, stamp: false },
    { from: "closed", event: "success", to: "closed", admit: false, count: false, stamp: false },
    { from: "closed", event: "failure", to: "closed", admit: false, count: true, stamp: false },
    { from: "closed", event: "failure-tripping", to: "open", admit: false, count: false, stamp: true },
    { from: "open", event: "allow-early", to: "open", admit: false, count: false, stamp: false },
    { from: "open", event: "allow-due", to: "half-open", admit: true, count: false, stamp: true },
    { from: "open", event: "success", to: "closed", admit: false, count: false, stamp: false },
    { from: "open", event: "failure", to: "open", admit: false, count: false, stamp: false },
    { from: "open", event: "failure-tripping", to: "open", admit: false, count: false, stamp: false },
    { from: "half-open", event: "allow-early", to: "half-open", admit: false, count: false, stamp: false },
    { from: "half-open", event: "allow-due", to: "half-open", admit: true, count: false, stamp: true },
    { from: "half-open", event: "success", to: "closed", admit: false, count: false, stamp: false },
    { from: "half-open", event: "failure", to: "open", admit: false, count: false, stamp: true },
    { from: "half-open", event: "failure-tripping", to: "open", admit: false, count: false, stamp: true },
  )
}
