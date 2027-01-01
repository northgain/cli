package ng

import (
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// MostDropped is the largest file a drop copies into an agent, in bytes.
const MostDropped = 100 << 20

// ScreenshotName is what a picture pasted from the clipboard is called in its drop's folder.
const ScreenshotName = "screenshot.png"

// MacFile is a file on this Mac that a paste names, as found without following a link.
type MacFile struct {
	Path string
	Mode fs.FileMode
	Size int64
}

// DropFile is a file a drop copies: From on this Mac, To in the agent's container.
type DropFile struct {
	From, To string
}

// DropFolder is the folder in an agent's home that the files dropped at a moment are copied to.
func DropFolder(at time.Time) string {
	return AgentHome + "/drops/" + at.UTC().Format("20060102-150405.000000000")
}

// DroppedPaths reads text as a terminal writes the files dropped on it: absolute paths, each escaped or quoted as a shell word,
// with blanks between them. It is false for any other text, so that text is pasted as it is.
func DroppedPaths(text string) ([]string, bool) {
	var (
		paths  []string
		word   strings.Builder
		inWord bool
		quote  rune
		escape bool
	)
	for _, r := range text {
		switch {
		case escape:
			if quote == '"' && !strings.ContainsRune("$`\"\\\n", r) {
				word.WriteRune('\\')
			}
			word.WriteRune(r)
			escape = false
		case quote != 0 && r == quote:
			quote = 0
		case quote == '\'':
			word.WriteRune(r)
		case r == '\\':
			escape, inWord = true, true
		case quote == '"':
			word.WriteRune(r)
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if inWord {
				paths = append(paths, word.String())
				word.Reset()
				inWord = false
			}
		default:
			word.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		paths = append(paths, word.String())
	}
	if quote != 0 || escape || len(paths) == 0 {
		return nil, false
	}
	for _, p := range paths {
		if p == "/" || !path.IsAbs(p) || path.Clean(p) != p || automounted(p) {
			return nil, false
		}
	}
	return paths, true
}

// automounted is true under the folders where macOS mounts another machine's disk when a path is looked up,
// so text an agent printed cannot make the Mac reach out to a host, or hang on one that never answers.
func automounted(p string) bool {
	for _, root := range []string{"/net", "/Network"} {
		if p == root || strings.HasPrefix(p, root+"/") {
			return true
		}
	}
	return false
}

// PlanDrop names each file found in folder, keeping its name unless an earlier file has it.
// It refuses the whole drop when one of them is not a plain file of at most MostDropped bytes.
func PlanDrop(folder string, found []MacFile) ([]DropFile, *Diagnostic) {
	var files []DropFile
	taken := map[string]bool{}
	for _, f := range found {
		name := path.Base(f.Path)
		if refused := refuseDrop(f, name); refused != nil {
			return nil, refused
		}
		files = append(files, DropFile{From: f.Path, To: folder + "/" + freeName(name, taken)})
	}
	return files, nil
}

// DropTooLarge refuses what is over MostDropped bytes, naming it by what.
func DropTooLarge(what string, size int64) *Diagnostic {
	if size <= MostDropped {
		return nil
	}
	return dropRefused(what, fmt.Sprintf("is over %d MB", MostDropped>>20))
}

func dropRefused(what, why string) *Diagnostic {
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  fmt.Sprintf("ng copies only plain files of up to %d MB", MostDropped>>20),
		Detail:   what + " " + why,
	}
}

func refuseDrop(f MacFile, name string) *Diagnostic {
	shown := f.Path
	if hasControl(shown) {
		shown = strconv.Quote(shown)
	}
	switch {
	case f.Mode.IsDir():
		return dropRefused(shown, "is a folder")
	case f.Mode&fs.ModeSymlink != 0:
		return dropRefused(shown, "is a link")
	case !f.Mode.IsRegular():
		return dropRefused(shown, "is not a plain file")
	case hasControl(name):
		// Pasted to the harness, it would act as a key.
		return dropRefused(shown, "has a control character in its name")
	}
	return DropTooLarge(shown, f.Size)
}

func hasControl(text string) bool {
	return strings.ContainsFunc(text, actsOnTerminal)
}

func freeName(name string, taken map[string]bool) string {
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" {
		stem, ext = name, ""
	}
	free := name
	for n := 2; taken[free]; n++ {
		free = fmt.Sprintf("%s-%d%s", stem, n, ext)
	}
	taken[free] = true
	return free
}

// PasteStart and PasteEnd are what a terminal sends around a paste to a program that asked for it.
const (
	PasteStart = "\x1b[200~"
	PasteEnd   = "\x1b[201~"
)

// AsPaste is text as a terminal sends a paste, so a program takes none of it for a key or a command.
func AsPaste(text string) string { return PasteStart + text + PasteEnd }

// PastedPaths is paths as a terminal writes dropped files, so a harness reads them as DroppedPaths does.
func PastedPaths(paths []string) string {
	escaped := make([]string, len(paths))
	for i, p := range paths {
		var word strings.Builder
		for _, r := range p {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("/._-+,:@%=", r) {
				word.WriteByte('\\')
			}
			word.WriteRune(r)
		}
		escaped[i] = word.String()
	}
	return strings.Join(escaped, " ")
}
