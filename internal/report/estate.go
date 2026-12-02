package report

// Wave is one migration wave: VNFs whose dependencies are all in earlier waves.
type Wave struct {
	Number int      `json:"number"`
	VNFs   []string `json:"vnfs"`
	// Cycle marks the final wave of VNFs in (or behind) a dependency cycle;
	// they cannot be ordered automatically.
	Cycle bool `json:"cycle,omitempty"`
	// Risk is low, medium or high; RiskScore is 0-100 (see README).
	Risk      string   `json:"risk"`
	RiskScore int      `json:"risk_score"`
	Blocked   int      `json:"blocked"`
	Review    int      `json:"review"`
	Findings  []string `json:"findings,omitempty"` // non-Ready finding IDs touching the wave
}

// HostView is the per-host drill-down.
type HostView struct {
	Name     string   `json:"name"`
	Site     string   `json:"site,omitempty"`
	Platform string   `json:"platform,omitempty"`
	Worst    Severity `json:"worst"`
	VNFs     []string `json:"vnfs,omitempty"`
	Blocked  []string `json:"blocked,omitempty"` // finding IDs
	Review   []string `json:"review,omitempty"`  // finding IDs
}

// CapacityRow is the capacity headroom of one host. Pointer fields are nil
// when the inventory does not report them.
type CapacityRow struct {
	Host              string `json:"host"`
	LogicalCPUs       *int   `json:"logical_cpus,omitempty"`
	PinnableCPUs      *int   `json:"pinnable_cpus,omitempty"` // isolcpus when configured, else logical CPUs
	DedicatedVCPUs    int    `json:"dedicated_vcpus"`
	SharedVCPUs       int    `json:"shared_vcpus"`
	MemoryMB          *int   `json:"memory_mb,omitempty"`
	VNFMemoryMB       int    `json:"vnf_memory_mb"`
	HugepageMB        *int   `json:"hugepage_mb,omitempty"`
	HugepageDemandMB  int    `json:"hugepage_demand_mb"`
	UnknownVNFs       int    `json:"unknown_vnfs,omitempty"` // VNFs without vcpus or memory_mb
	CPUHeadroomPct    *int   `json:"cpu_headroom_pct,omitempty"`
	MemoryHeadroomPct *int   `json:"memory_headroom_pct,omitempty"`
}

// TopFinding is a headline finding in the executive summary.
type TopFinding struct {
	ID       string   `json:"id"`
	Severity Severity `json:"severity"`
	Title    string   `json:"title"`
	Affected int      `json:"affected"`
}

// Executive is the executive summary of an assessment.
type Executive struct {
	Score         int          `json:"score"`
	Worst         Severity     `json:"worst"`
	Hosts         int          `json:"hosts"`
	VNFs          int          `json:"vnfs"`
	Waves         int          `json:"waves"`
	TopBlockers   []TopFinding `json:"top_blockers,omitempty"`
	HeadlineRisks []string     `json:"headline_risks,omitempty"`
}
