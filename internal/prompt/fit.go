package prompt

import (
	"errors"
	"runtime"
)

// MaxArgUnix is the maximum prompt argument size on Unix.
const MaxArgUnix = 100 << 10

// MaxArgWindows is the maximum prompt argument size on Windows.
const MaxArgWindows = 24 << 10

// ErrTooLarge means the required prompt sections exceed the argument limit.
var ErrTooLarge = errors.New("prompt too large to send; y copies it")

// MaxArg returns the maximum prompt argument size for the current OS.
func MaxArg() int {
	if runtime.GOOS == "windows" {
		return MaxArgWindows
	}
	return MaxArgUnix
}

// Fit builds a prompt that fits within the operating system's argument limit.
func Fit(in Input, opt Options, limit int) (Result, error) {
	return Prepare(in).Fit(opt, limit)
}

// Fit builds a prompt from the prepared input that fits within limit bytes.
func (p *Prepared) Fit(opt Options, limit int) (Result, error) {
	opt = normalizeOptions(opt)
	result := p.Build(opt)
	if len(result.Text) <= limit {
		return result, nil
	}

	var fits bool
	result, fits = p.fitTail(opt, limit)
	if fits {
		result.Trimmed = true
		return result, nil
	}

	dropped := make([]string, 0, 2)
	if opt.ChangedFiles {
		var didDrop bool
		result, opt, didDrop, fits = p.fitAfterDrop(opt, limit, "changed files")
		if didDrop {
			dropped = append(dropped, "changed files")
		}
		if fits {
			result.Trimmed = true
			result.Dropped = dropped
			return result, nil
		}
	}

	if opt.CIDefinition {
		var didDrop bool
		result, opt, didDrop, fits = p.fitAfterDrop(opt, limit, "CI job definition")
		if didDrop {
			dropped = append(dropped, "CI job definition")
		}
		if fits {
			result.Trimmed = true
			result.Dropped = dropped
			return result, nil
		}
	}

	return Result{}, ErrTooLarge
}

func (p *Prepared) fitAfterDrop(opt Options, limit int, section string) (Result, Options, bool, bool) {
	before := p.Build(opt)
	switch section {
	case "changed files":
		opt.ChangedFiles = false
	case "CI job definition":
		opt.CIDefinition = false
	}
	result := p.Build(opt)
	didDrop := before.Text != result.Text
	if len(result.Text) <= limit {
		return result, opt, didDrop, true
	}
	result, fits := p.fitTail(opt, limit)
	return result, opt, didDrop, fits
}

func (p *Prepared) fitTail(opt Options, limit int) (Result, bool) {
	low := 1
	high := opt.MaxTokens
	lowOptions := opt
	lowOptions.MaxTokens = low
	lowest := p.Build(lowOptions)
	if len(lowest.Text) > limit {
		return lowest, false
	}

	best := lowest
	for low <= high {
		mid := low + (high-low)/2
		candidateOptions := opt
		candidateOptions.MaxTokens = mid
		candidate := p.Build(candidateOptions)
		if len(candidate.Text) <= limit {
			best = candidate
			low = mid + 1
		} else {
			high = mid - 1
		}
	}
	return best, true
}
