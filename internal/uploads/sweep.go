package uploads

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// orphanAge is how long an unreferenced Upload must sit before it counts as
// an Orphan (ADR-0041).
const orphanAge = 7 * 24 * time.Hour

// Sweep finds Orphans in the upload directory: files not named by any ref in
// refs, and at least orphanAge old. refs are raw reference strings; a ref
// counts only if it starts with URLPrefix, with the rest of it taken as the
// file name. Anything else, such as an external https:// URL, is ignored.
//
// Unless dryRun, each Orphan is deleted. The returned Orphan names are bare
// file names in directory (name) order. A missing directory yields nil, nil.
func (u *Uploads) Sweep(refs []string, now time.Time, dryRun bool) ([]string, error) {
	referenced := make(map[string]bool, len(refs))
	for _, ref := range refs {
		if name, ok := strings.CutPrefix(ref, URLPrefix); ok {
			referenced[name] = true
		}
	}

	entries, err := os.ReadDir(u.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read upload dir: %w", err)
	}

	var orphans []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()

		if referenced[name] {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			return nil, fmt.Errorf("stat %s: %w", name, err)
		}

		if now.Sub(info.ModTime()) < orphanAge {
			continue
		}

		if !dryRun {
			if err := os.Remove(filepath.Join(u.dir, name)); err != nil {
				return nil, fmt.Errorf("remove %s: %w", name, err)
			}
		}

		orphans = append(orphans, name)
	}

	return orphans, nil
}
