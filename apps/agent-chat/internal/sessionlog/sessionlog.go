// Package sessionlog reads the token counts a local client wrote to its own session log.
// It keeps a record's time, id and usage numbers and nothing else of a line.
package sessionlog

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// Usage is what one session spent in a window. Input includes Cached.
type Usage struct {
	Cost   *float64
	Input  int64
	Cached int64
	Output int64
}

var sessionID = regexp.MustCompile("^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$")

// chunk is how much of a log is read per step, from its end backwards.
var chunk = 1 << 20

type counts struct{ input, cached, output int64 }

func (c counts) minus(o counts) counts {
	return counts{c.input - o.input, c.cached - o.cached, c.output - o.output}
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
	// glob locates the session's file below the user's home directory.
	glob func(home, session string) string
	// marker is text every usage line contains; lines without it are not decoded.
	marker []byte
	parse  func(line []byte) (record, bool)
}

var formats = map[string]format{
	"codex": {
		glob: func(home, s string) string {
			return filepath.Join(home, ".codex", "sessions", "*", "*", "*", "rollout-*"+s+"*.jsonl")
		},
		marker: []byte(`"token_count"`),
		parse: func(line []byte) (record, bool) {
			type tokens struct {
				Input  int64 `json:"input_tokens"`
				Cached int64 `json:"cached_input_tokens"`
				Output int64 `json:"output_tokens"`
			}
			var v struct {
				Timestamp string `json:"timestamp"`
				Type      string `json:"type"`
				Payload   struct {
					Type string `json:"type"`
					Info *struct {
						Total *tokens `json:"total_token_usage"`
						Last  tokens  `json:"last_token_usage"`
					} `json:"info"`
				} `json:"payload"`
			}
			if json.Unmarshal(line, &v) != nil || v.Type != "event_msg" || v.Payload.Type != "token_count" || v.Payload.Info == nil || v.Payload.Info.Total == nil {
				return record{}, false
			}
			at, err := time.Parse(time.RFC3339Nano, v.Timestamp)
			t, l := v.Payload.Info.Total, v.Payload.Info.Last
			return record{at: at, cumulative: true, n: counts{t.Input, t.Cached, t.Output}, last: counts{l.Input, l.Cached, l.Output}}, err == nil
		},
	},
	"claude-code": {
		glob:   func(home, s string) string { return filepath.Join(home, ".claude", "projects", "*", s+".jsonl") },
		marker: []byte(`"usage"`),
		parse: func(line []byte) (record, bool) {
			var v struct {
				Timestamp string `json:"timestamp"`
				Type      string `json:"type"`
				Message   struct {
					ID    string `json:"id"`
					Usage *struct {
						Input    int64 `json:"input_tokens"`
						Output   int64 `json:"output_tokens"`
						Read     int64 `json:"cache_read_input_tokens"`
						Creation int64 `json:"cache_creation_input_tokens"`
					} `json:"usage"`
				} `json:"message"`
			}
			if json.Unmarshal(line, &v) != nil || v.Type != "assistant" || v.Message.Usage == nil || v.Message.ID == "" {
				return record{}, false
			}
			at, err := time.Parse(time.RFC3339Nano, v.Timestamp)
			u := v.Message.Usage
			return record{at: at, id: v.Message.ID, n: counts{u.Input + u.Read + u.Creation, u.Read, u.Output}}, err == nil
		},
	},
	"omp": {
		glob: func(home, s string) string {
			return filepath.Join(home, ".omp", "agent", "sessions", "*", "*_"+s+".jsonl")
		},
		marker: []byte(`"usage"`),
		parse: func(line []byte) (record, bool) {
			var v struct {
				Timestamp string `json:"timestamp"`
				Type      string `json:"type"`
				ID        string `json:"id"`
				Message   struct {
					Role  string `json:"role"`
					Usage *struct {
						Input      int64 `json:"input"`
						Output     int64 `json:"output"`
						CacheRead  int64 `json:"cacheRead"`
						CacheWrite int64 `json:"cacheWrite"`
						Cost       *struct {
							Total float64 `json:"total"`
						} `json:"cost"`
					} `json:"usage"`
				} `json:"message"`
			}
			if json.Unmarshal(line, &v) != nil || v.Type != "message" || v.Message.Role != "assistant" || v.Message.Usage == nil || v.ID == "" {
				return record{}, false
			}
			at, err := time.Parse(time.RFC3339Nano, v.Timestamp)
			u := v.Message.Usage
			r := record{at: at, id: v.ID, n: counts{u.Input + u.CacheRead + u.CacheWrite, u.CacheRead, u.Output}}
			if u.Cost != nil {
				r.cost = &u.Cost.Total
			}
			return r, err == nil
		},
	},
}

// Supported reports whether a client's session log can be read.
func Supported(client string) bool {
	_, ok := formats[client]
	return ok
}

// Read sums the usage a session logged with start < time <= end. found is false when the
// client or session is not readable here or the window holds no usage record.
func Read(home, client, session string, start, end time.Time) (usage Usage, found bool, err error) {
	f, ok := formats[client]
	if !ok || !sessionID.MatchString(session) {
		return Usage{}, false, nil
	}
	paths, err := filepath.Glob(f.glob(home, session))
	if err != nil || len(paths) == 0 {
		return Usage{}, false, err
	}
	var total counts
	var cost float64
	priced := false
	for _, path := range paths {
		records, err := window(path, f, start, end)
		if err != nil {
			return Usage{}, false, err
		}
		// records run from the newest back to the baseline at or before start, if the log has one.
		for i, r := range records {
			if !r.at.After(start) {
				continue
			}
			found = true
			n := r.n
			if r.cumulative {
				if i+1 < len(records) {
					n = r.n.minus(records[i+1].n)
				}
				// A total that went down was reset; the call's own count is all that is known.
				if n.input < 0 || n.cached < 0 || n.output < 0 {
					n = r.last
				}
			}
			total.input, total.cached, total.output = total.input+n.input, total.cached+n.cached, total.output+n.output
			if r.cost != nil {
				cost, priced = cost+*r.cost, true
			}
		}
	}
	usage = Usage{Input: total.input, Cached: total.cached, Output: total.output}
	if priced {
		usage.Cost = &cost
	}
	return usage, found, nil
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
	seen := map[string]bool{}
	err = reverseLines(file, func(line []byte) bool {
		if !bytes.Contains(line, f.marker) {
			return true
		}
		r, ok := f.parse(line)
		if !ok || r.at.After(end) || r.id != "" && seen[r.id] {
			return true
		}
		if r.id != "" {
			seen[r.id] = true
		}
		out = append(out, r)
		return r.at.After(start)
	})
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
