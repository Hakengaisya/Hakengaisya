package domain

// VerdictRef links a verdict card to one version of a dispute awaiting the owner's verdict.
type VerdictRef struct {
	Project       string
	Dispute       string
	Version       int
	PackageDigest string
}
