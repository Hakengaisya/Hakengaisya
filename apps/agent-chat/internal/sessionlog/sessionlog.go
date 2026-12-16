// Package sessionlog reads the token counts a local client wrote to its own session log.
// It keeps a record's time, id and usage numbers and nothing else of a line.
package sessionlog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Usage is what one session spent in a window. Input includes the cached part. Cached and Cost
// are nil unless every record in the window stated them.
type Usage struct {
	Cached *int64
	Cost   *float64
	Input  int64
	Output int64
}

var errInvalid = errors.New("session log holds an invalid usage record")

var sessionID = regexp.MustCompile("^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$")

// chunk is how much of a log is read per step, from its end backwards.
var chunk = 1 << 20

type counts struct {
	input, cached, output int64
	// cacheKnown is false when the record did not state its cached input.
	cacheKnown bool
}

func (c counts) minus(o counts) counts {
	return counts{c.input - o.input, c.cached - o.cached, c.output - o.output, c.cacheKnown && o.cacheKnown}
}

func (c counts) valid() bool {
	return c.input >= 0 && c.cached >= 0 && c.output >= 0 && c.cached <= c.input
}

// record is one usage line. A cumulative record carries the session total and its last call.
type record struct {
	at         time.Time
	id         string
	cost       *float64
	n          counts
	last       counts
	cumulative bool
}

type format struct {
	// root, below the home directory, holds every session file of the client.
	root []string
	// name is the session file's pattern below root.
	name func(session string) string
	// marker is text every usage line contains; lines without it are not decoded.
	marker []byte
	// parse reports ok=false for a line that is no usage record and an error for one that is
	// but cannot be trusted.
	parse func(line []byte) (r record, ok bool, err error)
}

// decode reads a usage object. A missing or mistyped required number is an error, never a zero.
func decode(raw json.RawMessage, into any, required ...**int64) error {
	if err := json.Unmarshal(raw, into); err != nil {
		return errInvalid
	}
	for _, p := range required {
		if *p == nil {
			return errInvalid
		}
	}
	return nil
}

// parts adds the components of an input count. A negative one is an error, so it cannot cancel
// against the others.
func parts(values ...*int64) (int64, error) {
	var sum int64
	for _, p := range values {
		if p == nil {
			continue
		}
		if *p < 0 {
			return 0, errInvalid
		}
		sum += *p
	}
	return sum, nil
}

func value(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func stamp(text string) (time.Time, error) {
	at, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return at, errInvalid
	}
	return at, nil
}

type codexTokens struct {
	Input  *int64 `json:"input_tokens"`
	Cached *int64 `json:"cached_input_tokens"`
	Output *int64 `json:"output_tokens"`
}

var formats = map[string]format{
	"codex": {
		root:   []string{".codex", "sessions"},
		name:   func(s string) string { return filepath.Join("*", "*", "*", "rollout-*"+s+"*.jsonl") },
		marker: []byte(`"token_count"`),
		parse: func(line []byte) (record, bool, error) {
			var v struct {
				Timestamp string `json:"timestamp"`
				Type      string `json:"type"`
				Payload   struct {
					Type string `json:"type"`
					Info *struct {
						Total json.RawMessage `json:"total_token_usage"`
						Last  json.RawMessage `json:"last_token_usage"`
					} `json:"info"`
				} `json:"payload"`
			}
			if json.Unmarshal(line, &v) != nil || v.Type != "event_msg" || v.Payload.Type != "token_count" || v.Payload.Info == nil || len(v.Payload.Info.Total) == 0 {
				return record{}, false, nil
			}
			r := record{cumulative: true}
			var total, last codexTokens
			if json.Unmarshal(v.Payload.Info.Total, &total) != nil || total.Input == nil || total.Output == nil {
				return r, false, errInvalid
			}
			r.n = counts{*total.Input, value(total.Cached), *total.Output, total.Cached != nil}
			// The last call's own count is only needed after a reset; without it a reset is invalid.
			r.last = counts{input: -1}
			if len(v.Payload.Info.Last) > 0 && json.Unmarshal(v.Payload.Info.Last, &last) == nil && last.Input != nil && last.Output != nil {
				r.last = counts{*last.Input, value(last.Cached), *last.Output, last.Cached != nil}
			}
			// Codex records carry no id; the time and running total name one for a later re-read.
			r.id = fmt.Sprintf("%s/%d/%d", v.Timestamp, r.n.input, r.n.output)
			var err error
			r.at, err = stamp(v.Timestamp)
			return r, err == nil, err
		},
	},
	"claude-code": {
		root:   []string{".claude", "projects"},
		name:   func(s string) string { return filepath.Join("*", s+".jsonl") },
		marker: []byte(`"usage"`),
		parse: func(line []byte) (record, bool, error) {
			var v struct {
				Timestamp string `json:"timestamp"`
				Type      string `json:"type"`
				Message   struct {
					ID    string          `json:"id"`
					Usage json.RawMessage `json:"usage"`
				} `json:"message"`
			}
			if json.Unmarshal(line, &v) != nil || v.Type != "assistant" || len(v.Message.Usage) == 0 || string(v.Message.Usage) == "null" {
				return record{}, false, nil
			}
			var u struct {
				Input    *int64 `json:"input_tokens"`
				Output   *int64 `json:"output_tokens"`
				Read     *int64 `json:"cache_read_input_tokens"`
				Creation *int64 `json:"cache_creation_input_tokens"`
			}
			if err := decode(v.Message.Usage, &u, &u.Input, &u.Output); err != nil || v.Message.ID == "" {
				return record{}, false, errInvalid
			}
			input, err := parts(u.Input, u.Read, u.Creation)
			if err != nil {
				return record{}, false, err
			}
			at, err := stamp(v.Timestamp)
			return record{at: at, id: v.Message.ID, n: counts{input, value(u.Read), *u.Output, u.Read != nil}}, err == nil, err
		},
	},
	"omp": {
		root:   []string{".omp", "agent", "sessions"},
		name:   func(s string) string { return filepath.Join("*", "*_"+s+".jsonl") },
		marker: []byte(`"usage"`),
		parse: func(line []byte) (record, bool, error) {
			var v struct {
				Timestamp string `json:"timestamp"`
				Type      string `json:"type"`
				ID        string `json:"id"`
				Message   struct {
					Role  string          `json:"role"`
					Usage json.RawMessage `json:"usage"`
				} `json:"message"`
			}
			if json.Unmarshal(line, &v) != nil || v.Type != "message" || v.Message.Role != "assistant" || len(v.Message.Usage) == 0 || string(v.Message.Usage) == "null" {
				return record{}, false, nil
			}
			var u struct {
				Input      *int64 `json:"input"`
				Output     *int64 `json:"output"`
				CacheRead  *int64 `json:"cacheRead"`
				CacheWrite *int64 `json:"cacheWrite"`
				Cost       *struct {
					Total *float64 `json:"total"`
				} `json:"cost"`
			}
			if err := decode(v.Message.Usage, &u, &u.Input, &u.Output); err != nil || v.ID == "" {
				return record{}, false, errInvalid
			}
			input, err := parts(u.Input, u.CacheRead, u.CacheWrite)
			if err != nil {
				return record{}, false, err
			}
			r := record{id: v.ID, n: counts{input, value(u.CacheRead), *u.Output, u.CacheRead != nil}}
			if u.Cost != nil && u.Cost.Total != nil {
				if c := *u.Cost.Total; c < 0 || math.IsNaN(c) || math.IsInf(c, 0) {
					return r, false, errInvalid
				}
				r.cost = u.Cost.Total
			}
			r.at, err = stamp(v.Timestamp)
			return r, err == nil, err
		},
	},
}

// Call is one model call a session logged. Input includes the cached part. Cached and Cost are
// nil when the record does not state them. ID is the same whenever the log is read again.
type Call struct {
	At     time.Time
	ID     string
	Cached *int64
	Cost   *float64
	Input  int64
	Output int64
}

// Calls returns the model calls a session logged with start < time <= end, newest first. found
// is false when the client or session is not readable here or the session does not have exactly
// one log file inside the client's own directory. An untrustworthy record at or after start is
// an error.
func Calls(home, client, session string, start, end time.Time) (calls []Call, found bool, err error) {
	f, ok := formats[client]
	if !ok || !sessionID.MatchString(session) {
		return nil, false, nil
	}
	root := filepath.Join(append([]string{home}, f.root...)...)
	paths, err := filepath.Glob(filepath.Join(root, f.name(session)))
	if err != nil || len(paths) != 1 {
		return nil, false, err
	}
	if !plain(root, paths[0]) {
		return nil, false, nil
	}
	records, err := window(paths[0], f, start, end)
	if err != nil {
		return nil, false, err
	}
	// records run from the newest back to the baseline at or before start, if the log has one.
	for i, r := range records {
		if !r.at.After(start) {
			continue
		}
		n := r.n
		if r.cumulative {
			// Without an earlier record the total may include work from before the window, and a
			// total that went down was reset. Either way only the call's own count is known.
			n = r.last
			if i+1 < len(records) {
				if d := r.n.minus(records[i+1].n); d.input >= 0 && d.cached >= 0 && d.output >= 0 {
					n = d
				}
			}
		}
		if !n.valid() {
			return nil, false, errInvalid
		}
		c := Call{At: r.at, ID: r.id, Input: n.input, Output: n.output, Cost: r.cost}
		if n.cacheKnown {
			c.Cached = &n.cached
		}
		calls = append(calls, c)
	}
	return calls, true, nil
}

// add sums a call into u. Cached and Cost stay known only while every call so far, counted by
// calls, stated them.
func (u *Usage) add(c Call, calls int) {
	u.Input, u.Output = u.Input+c.Input, u.Output+c.Output
	if calls == 0 || u.Cached != nil {
		u.Cached = sum(u.Cached, c.Cached)
	}
	if calls == 0 || u.Cost != nil {
		u.Cost = sum(u.Cost, c.Cost)
	}
}

// sum returns a new total of two stated values, or nil when the second is unknown.
func sum[T int64 | float64](total, next *T) *T {
	if next == nil {
		return nil
	}
	v := *next
	if total != nil {
		v += *total
	}
	return &v
}

// Read sums the usage a session logged with start < time <= end. found is false, and nothing
// should be recorded, when Calls finds no readable log or the window holds no tokens.
func Read(home, client, session string, start, end time.Time) (usage Usage, found bool, err error) {
	calls, found, err := Calls(home, client, session, start, end)
	if err != nil || !found {
		return Usage{}, false, err
	}
	for i, c := range calls {
		usage.add(c, i)
	}
	if usage.Input == 0 && usage.Output == 0 {
		return Usage{}, false, nil
	}
	return usage, true, nil
}

// plain reports whether path is a regular file reached from root without a symbolic link or a
// Windows junction, either of which could lead out of the client's session directory.
func plain(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	var mode os.FileMode
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		root = filepath.Join(root, part)
		info, err := os.Lstat(root)
		if err != nil || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return false
		}
		mode = info.Mode()
	}
	return mode.IsRegular()
}

// window returns the file's usage records at or before end, newest first, ending with the first
// one at or before start. A repeated id keeps its last line, which holds the final count.
func window(path string, f format, start, end time.Time) ([]record, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var out []record
	var bad error
	seen := map[string]bool{}
	err = reverseLines(file, func(line []byte) bool {
		if !bytes.Contains(line, f.marker) {
			return true
		}
		r, ok, err := f.parse(line)
		if err != nil {
			bad = err
			return false
		}
		if !ok || r.at.After(end) || r.id != "" && seen[r.id] {
			return true
		}
		if r.id != "" {
			seen[r.id] = true
		}
		out = append(out, r)
		return r.at.After(start)
	})
	if err == nil {
		err = bad
	}
	return out, err
}

// reverseLines calls fn with each line from the last to the first until fn returns false.
func reverseLines(file *os.File, fn func([]byte) bool) error {
	size, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	buf := make([]byte, chunk)
	var tail []byte
	for size > 0 {
		n := int64(len(buf))
		if n > size {
			n = size
		}
		size -= n
		if _, err := file.ReadAt(buf[:n], size); err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		data := append(buf[:n:n], tail...)
		for {
			i := bytes.LastIndexByte(data, '\n')
			if i < 0 {
				break
			}
			if line := data[i+1:]; len(line) > 0 && !fn(line) {
				return nil
			}
			data = data[:i]
		}
		tail = append(tail[:0:0], data...)
	}
	if len(tail) > 0 {
		fn(tail)
	}
	return nil
}
