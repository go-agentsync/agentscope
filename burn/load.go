package burn

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// cacheVersion changes when what a FileSummary holds does, so an old cache is
// rebuilt rather than read as the new shape.
const cacheVersion = 2

type cachedFile struct {
	Size int64        `json:"size"`
	Mod  int64        `json:"mod"`
	Sum  *FileSummary `json:"sum"`
}

type cacheDoc struct {
	Version int                    `json:"v"`
	Files   map[string]*cachedFile `json:"files"`
}

// Stats says what a Load did.
type Stats struct {
	Files, Read, Cached, Unreadable int
	Bytes                           int64
	Skipped                         int
}

// Load summarizes every transcript under root written at or after cutoff. A file
// whose size and modification time are those the cache holds is not read again;
// cacheFile "" keeps no cache. A cache that cannot be read is rebuilt. A transcript
// that cannot be opened is counted in Stats.Unreadable, never taken as empty.
func Load(root, cacheFile string, cutoff time.Time) ([]*FileSummary, Stats) {
	var st Stats
	old := cacheDoc{Files: map[string]*cachedFile{}}
	if cacheFile != "" {
		if raw, err := os.ReadFile(cacheFile); err == nil {
			var d cacheDoc
			if json.Unmarshal(raw, &d) == nil && d.Version == cacheVersion && d.Files != nil {
				old = d
			}
		}
	}
	next := cacheDoc{Version: cacheVersion, Files: map[string]*cachedFile{}}
	var out []*FileSummary
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".jsonl") || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.ModTime().Before(cutoff) {
			return nil
		}
		st.Files++
		if c := old.Files[p]; c != nil && c.Size == info.Size() && c.Mod == info.ModTime().UnixNano() {
			st.Cached++
			next.Files[p] = c
			out = append(out, c.Sum)
			return nil
		}
		sum, err := Summarize(p)
		if err != nil {
			st.Unreadable++
			return nil
		}
		st.Read++
		st.Bytes += info.Size()
		st.Skipped += sum.Skipped
		next.Files[p] = &cachedFile{Size: info.Size(), Mod: info.ModTime().UnixNano(), Sum: sum}
		out = append(out, sum)
		return nil
	})
	if cacheFile != "" && st.Read > 0 || cacheFile != "" && len(next.Files) != len(old.Files) {
		save(cacheFile, next)
	}
	return out, st
}

// save writes the cache atomically; a failure only costs the next run a rescan.
func save(cacheFile string, d cacheDoc) {
	raw, err := json.Marshal(d)
	if err != nil || os.MkdirAll(filepath.Dir(cacheFile), 0o755) != nil {
		return
	}
	tmp := cacheFile + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) != nil || os.Rename(tmp, cacheFile) != nil {
		_ = os.Remove(tmp)
	}
}
