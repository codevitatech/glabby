package model

// MergeRequestDetail holds the overview metadata and per-file diff stats of a
// merge request. Fork is true when SourceProject != TargetProject.
type MergeRequestDetail struct {
	// State is "open", "merged", "closed" or "locked"; empty when the server did not say.
	State                                             string
	Description, WebURL, SourceProject, TargetProject string
	Fork                                              bool
	Files                                             []FileStat
	FileCount, Additions, Deletions                   int
}

// FileStat is the line-change summary of one path in a merge request.
type FileStat struct {
	Path                 string
	Additions, Deletions int
}

// FileDiff is the unified diff and flags of one changed file in a merge request.
// Status is 'A', 'D', 'R' or 'M'.
type FileDiff struct {
	OldPath, NewPath                                  string
	Status                                            byte
	Diff                                              string
	Binary, TooLarge, Collapsed, Generated, Truncated bool
	Additions, Deletions                              int
}

// MergeRequestDiffs holds the capped file diffs of a merge request. More counts
// read files past the 300-file cap; Truncated reports whether the 4 MiB total
// cap (or a /changes overflow) cut any diff content.
type MergeRequestDiffs struct {
	Files     []FileDiff
	More      int
	Truncated bool
}
