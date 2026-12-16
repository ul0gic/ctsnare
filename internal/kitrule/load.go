// Does:  Loads IOK rule files from a folder or one file into a Set, skipping each file it cannot use with a fixed reason.
// Holds: A link named as the path is refused unread, each file read is the file examined and never past MaxRuleFileBytes, and a skipped file never stops the load.

package kitrule

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/ul0gic/ctsnare/internal/domainutil"
)

const maxTextRunes = 200

// Does:  Running totals of the set being built, checked against the set caps before a rule joins it.
type loader struct {
	set       *Set
	report    LoadReport
	allValues int
}

var (
	ErrIsLink = errors.New("is a link")

	errNotRuleFile = errors.New("neither a folder nor a regular file")
	errChanged     = errors.New("changed while it was opened")
	errTooLarge    = errors.New("rule file too large")
)

func Load(path string) (*Set, LoadReport, error) {
	l := &loader{set: &Set{}}
	if path == "" {
		return l.set, l.report, nil
	}
	path = filepath.Clean(path)
	parent, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, LoadReport{}, err
	}
	err = errors.Join(l.loadPath(parent, filepath.Base(path)), parent.Close())
	if err != nil {
		return nil, LoadReport{}, err
	}
	return l.set, l.report, nil
}

// Does:  Examines name under parent without following a link, then loads it as a folder or as one rule file.
func (l *loader) loadPath(parent *os.Root, name string) error {
	info, err := parent.Lstat(name)
	if err != nil {
		return err
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		return ErrIsLink
	case info.IsDir():
		dir, err := parent.OpenRoot(name)
		if err != nil {
			return err
		}
		return errors.Join(l.loadDir(dir, info), dir.Close())
	case info.Mode().IsRegular():
		data, err := readRuleFile(parent, name, info)
		if err != nil && !errors.Is(err, errTooLarge) {
			return err
		}
		l.add(name, data, err)
		return nil
	}
	return errNotRuleFile
}

// Does:  Loads every .yml and .yaml file directly in dir, in name order, once dir is shown to be the folder examined.
func (l *loader) loadDir(dir *os.Root, examined fs.FileInfo) error {
	held, err := dir.Stat(".")
	if err != nil {
		return err
	}
	// Why: OpenRoot follows a link, so a folder swapped in after Lstat is refused here.
	if !os.SameFile(examined, held) {
		return errChanged
	}
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".yml") && !strings.HasSuffix(name, ".yaml") {
			continue
		}
		if len(l.set.rules) == MaxRules {
			l.skip(name, reasonRuleLimit)
			continue
		}
		info, err := dir.Lstat(name)
		// Why: Opening a named pipe blocks until a writer appears, and a link may lead anywhere in the folder.
		if err != nil || !info.Mode().IsRegular() {
			l.skip(name, reasonUnreadable)
			continue
		}
		data, err := readRuleFile(dir, name, info)
		l.add(name, data, err)
	}
	return nil
}

// Does:  Reads at most MaxRuleFileBytes of name, refusing a file that is not the one examined; anything longer is errTooLarge.
func readRuleFile(dir *os.Root, name string, examined fs.FileInfo) ([]byte, error) {
	f, err := dir.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	held, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(examined, held) {
		return nil, errChanged
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxRuleFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxRuleFileBytes {
		return nil, errTooLarge
	}
	return data, nil
}

func (l *loader) skip(name, reason string) {
	l.report.Skipped = append(l.report.Skipped, Skip{File: cleanName(name), Reason: reason})
}

func cleanName(name string) string {
	return domainutil.CleanText(name, maxTextRunes)
}

// Does:  Compiles one file's bytes and adds the rule to the set, or records why it was skipped.
func (l *loader) add(name string, data []byte, readErr error) {
	switch {
	case errors.Is(readErr, errTooLarge):
		l.skip(name, reasonTooLarge)
		return
	case readErr != nil:
		l.skip(name, reasonUnreadable)
		return
	}
	c, reason := compileRule(data)
	if reason != "" {
		l.skip(name, reason)
		return
	}
	if l.allValues+c.allValues > MaxSetValues || l.set.insts+c.insts > MaxSetInsts {
		l.skip(name, reasonSetTooLarge)
		return
	}
	c.rule.File = cleanName(name)
	l.allValues += c.allValues
	l.set.values += c.litValues
	l.set.insts += c.insts
	l.set.rules = append(l.set.rules, c)
	l.report.Loaded++
}

// Does:  Turns one file into a compiled rule, or returns the skip reason that applies first.
func compileRule(data []byte) (compiled, string) {
	root, ok := oneDocument(data)
	if !ok {
		return compiled{}, reasonNotRule
	}
	title, detection, tags, ok := ruleParts(root)
	if !ok {
		return compiled{}, reasonNotRule
	}
	if reason := fieldsNeedMore(detection); reason != "" {
		return compiled{}, reason
	}
	c, reason := compileDetection(detection)
	if reason != "" {
		return compiled{}, reason
	}
	c.rule.Title = title
	c.rule.Tags = tags
	return c, ""
}

// Does:  Parses data as YAML and returns the root node of its only document; false for none, two or more, or a syntax error.
func oneDocument(data []byte) (*yaml.Node, bool) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, false
	}
	var next yaml.Node
	if err := dec.Decode(&next); !errors.Is(err, io.EOF) {
		return nil, false
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return nil, false
	}
	return resolve(doc.Content[0]), true
}

// Does:  Follows an alias to the node it names; an alias always names a node that is not itself an alias.
func resolve(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode {
		return n.Alias
	}
	return n
}

// Does:  Reads title, detection and tags from the top-level mapping; false when the shape is not a rule's.
func ruleParts(root *yaml.Node) (title string, detection *yaml.Node, tags []string, ok bool) {
	parts, ok := topKeys(root)
	if !ok {
		return "", nil, nil, false
	}
	titleNode, detection := parts["title"], parts["detection"]
	if titleNode == nil || !isText(titleNode) || detection == nil || detection.Kind != yaml.MappingNode {
		return "", nil, nil, false
	}
	if t := parts["tags"]; t != nil {
		if tags, ok = textList(t); !ok {
			return "", nil, nil, false
		}
	}
	title = domainutil.CleanText(titleNode.Value, maxTextRunes)
	return title, detection, tags, title != ""
}

// Does:  Returns the values of the top-level keys a rule reads; false when root is not a mapping or one of them repeats.
func topKeys(root *yaml.Node) (map[string]*yaml.Node, bool) {
	if root.Kind != yaml.MappingNode {
		return nil, false
	}
	parts := map[string]*yaml.Node{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key := resolve(root.Content[i])
		if key.Kind != yaml.ScalarNode {
			return nil, false
		}
		switch key.Value {
		case "title", "detection", "tags":
			// Why: YAML 1.2 section 3.2.1.1 requires mapping keys to be unique; a repeated key leaves the rule ambiguous.
			if parts[key.Value] != nil {
				return nil, false
			}
			parts[key.Value] = resolve(root.Content[i+1])
		}
	}
	return parts, true
}

// Does:  Reports whether n is a scalar that is not null.
func isText(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.Tag != "!!null"
}

func textList(n *yaml.Node) ([]string, bool) {
	if n.Kind != yaml.SequenceNode {
		return nil, false
	}
	out := make([]string, 0, len(n.Content))
	for _, e := range n.Content {
		e = resolve(e)
		if !isText(e) {
			return nil, false
		}
		out = append(out, domainutil.CleanText(e.Value, maxTextRunes))
	}
	return out, true
}
