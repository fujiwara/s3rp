// Code generated from the Go transition table. DO NOT EDIT.
// Regenerate: S3RP_QUINT_UPDATE=1 go test ./s3gw -run TestReportTable
module ReportTable {
  pure val ReportSteps = Set(
    { outcome: "returned", response: "pending", document: false, observe: true, abort: false },
    { outcome: "returned", response: "started", document: false, observe: true, abort: false },
    { outcome: "failed", response: "pending", document: true, observe: true, abort: false },
    { outcome: "failed", response: "started", document: false, observe: true, abort: false },
    { outcome: "panicked", response: "pending", document: true, observe: true, abort: false },
    { outcome: "panicked", response: "started", document: false, observe: true, abort: true },
    { outcome: "aborted", response: "pending", document: false, observe: false, abort: true },
    { outcome: "aborted", response: "started", document: false, observe: false, abort: true },
  )
}
