// Package sandbox runs shell commands so that only the files of the approved
// plan reach the project. A command sees the project through a staging layer:
// its writes land there, and Keep copies the planned files out once every
// process of the command is dead.
//
// Engine is the seam for another backend (a microVM). The one implementation
// here uses bubblewrap and overlayfs and exists on Linux only.
package sandbox

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"slices"
	"time"
)

var (
	// ErrUnavailable says no safe sandbox exists here; Status has the reason.
	ErrUnavailable = errors.New("sandbox: not available")
	// ErrUnsafeProject says this project folder cannot be sandboxed.
	ErrUnsafeProject = errors.New("sandbox: this project folder cannot be sandboxed")
	// ErrNotStarted says the box failed before the command ran.
	ErrNotStarted = errors.New("sandbox: the box did not start")
	// ErrKilled says something outside killed the box while the command ran.
	ErrKilled = errors.New("sandbox: the box was killed while the command ran")
	// ErrGitNeedsHost says this git command cannot run in the box: it, or the
	// repository's settings, would run other programs or lose their effect.
	ErrGitNeedsHost = errors.New("sandbox: run this git command outside the sandbox")
	// ErrDiskLimit says the command wrote too much and was stopped. The layer
	// is dropped.
	ErrDiskLimit = errors.New("sandbox: the command wrote too much")
	// ErrDrafts says a command with network changed files that already wait in
	// the layer and that it did not get (see Command.Lend). It could not see them,
	// so nothing it wrote was taken; the layer is as before.
	ErrDrafts = errors.New("sandbox: the command would overwrite files that wait in the sandbox")
	// ErrMoved says that a file, or the layer, is not what the caller saw.
	ErrMoved = errors.New("sandbox: it changed meanwhile")
	// ErrLink says that a path leads through a link that a command made.
	ErrLink = errors.New("sandbox: a command made a link here, and the file tools do not follow it")
	// ErrLayerGone says the layer was dropped: closed, or its last command was
	// cancelled or could not be stopped.
	ErrLayerGone = errors.New("sandbox: the staging layer was dropped")
)

// State says what protects a shell command on this machine.
type State int

const (
	// Active: commands run in the box.
	Active State = iota
	// Unavailable: Linux, but no safe box can start.
	Unavailable
	// Container: Konsolai itself runs in a container and no inner box starts.
	Container
	// Unsupported: this system has no engine (macOS, Windows).
	Unsupported
)

// Status is the result of probing the machine.
type Status struct {
	State State
	// Method is how the staging layer is mounted: "overlay" (bubblewrap
	// mounts it) or "unshare" (an outer user namespace mounts it).
	Method string
	// Reason and Fix are set when State is not Active.
	Reason string
	Fix    string
	// Desktop says that a command with network can also reach programs of the
	// desktop session, such as X11: the kernel is too old to close their
	// sockets. The network question must say so.
	Desktop bool
}

// Label is the short text a frontend shows, or "" when the box is active.
func (s Status) Label() string {
	switch s.State {
	case Active:
		return ""
	case Container:
		return "container, no inner sandbox"
	default:
		return "no sandbox"
	}
}

// Engine starts staging layers.
type Engine interface {
	// Status probes once and remembers the answer.
	Status(ctx context.Context) Status
	// CheckProject says why this project folder cannot be sandboxed, or nil.
	CheckProject(dir string) error
	// Open creates an empty layer over the project.
	Open(ctx context.Context, t Turn) (Layer, error)
}

// Turn describes one staging layer.
type Turn struct {
	// Project is the project root.
	Project string
	// Hide lists files and folders the box must see as empty, such as the
	// Konsolai configuration when it lies inside the project.
	Hide []string
	// ExtraSensitive are the safety.extra_sensitive_paths globs.
	ExtraSensitive []string
	// GitName and GitEmail identify commits; the real git configuration is
	// not visible in the box.
	GitName, GitEmail string
	// GitIgnore is the user's global ignore file, if any. RunGit obeys it.
	GitIgnore string
	// Throwaway gives the layer its own empty caches. Scouts and git commands
	// use it: nothing an earlier command left behind can reach them.
	Throwaway bool
	// SealGit mounts .git of the project read-only: no command can even change a
	// copy of it.
	SealGit bool
	// Packages is a folder that SharePackages of another layer filled, or "". Its
	// packages and downloads are there read-only, below what this layer writes.
	Packages string
	// Downloads lets a Throwaway layer read what commands with network of earlier
	// turns downloaded.
	Downloads bool
	// Since is when the turn began, or zero for the time of Open. A setting of the
	// project that changed later is not the one the user started with.
	Since time.Time
	// Shared gives the shared files of the user's project, or is nil. Commands
	// without network find them in SharedDir and cannot change them. It is called
	// once, before the first such command.
	Shared func(context.Context) ([]SharedFile, error)
}

// SharedDir is where a command finds the shared files.
const SharedDir = "/box/shared"

// ProgramsDir is where a command finds Command.Programs.
const ProgramsDir = "/box/programs"

// SharedFile is one shared file. Name has no folder.
type SharedFile struct {
	Name string
	Data []byte
}

// Command is one bash command line.
type Command struct {
	Line string
	// Shown is Line as the user knows it, or "" when it is the same.
	Shown string
	// Dir is an absolute folder in the project, or below /tmp in the box. ""
	// is the project root.
	Dir string
	// Network opens all network, including localhost.
	Network bool
	// Lend are files that wait in the layer and that a command with network
	// gets, by path, with the Approval of the Loan that the user saw. Another
	// version stops the command before it starts, with ErrMoved.
	Lend map[string]string
	// Git holds the words of a command with network that safety.RemoteGit
	// accepts. git then sees the project's own settings, with the addresses and
	// passwords of its remotes, and its output is cleaned of them.
	Git [][]string
	// Install is set for a command with network that is one plain install.
	Install *PlainInstall
	// NoEnvFiles puts an empty file that cannot be changed over every
	// safety.EnvFiles of the project.
	NoEnvFiles bool
	// ReadOnly mounts the project read-only.
	ReadOnly bool
	// Programs are files or folders of the machine that the command finds
	// read-only in ProgramsDir, by the name they get there. They come from
	// Konsolai, never from the model.
	Programs map[string]string
	// Memory is the most that the command and all that it starts may take, or 0
	// for the limit of all commands alone. See limits.Group.StartWithin.
	Memory int64
	// Out receives stdout and stderr. When a Write blocks for seconds after
	// the command ended, Run returns without it, and it may finish later.
	Out io.Writer
}

// Outcome is how a command ended.
type Outcome struct {
	ExitCode int
	// OutputCut says that Out was too slow and missed the end.
	OutputCut bool
	// Replaced are new files of an earlier network command that this one wrote
	// again.
	Replaced []string
}

// GitCommand is a list of git commands; each runs only when the one before
// succeeded. The words are passed to git as they are, without a shell.
type GitCommand struct {
	// Args holds the words after "git", such as {"commit", "-m", "text"}.
	Args [][]string
	Dir  string
	Out  io.Writer
}

// Layer is one turn's staging layer. Its methods are safe for concurrent use
// and wait for a running command.
type Layer interface {
	// SetPlan names the files Keep may copy. Only an approved plan belongs
	// here.
	SetPlan(files []string)
	// Run runs one command and returns when all its processes are dead. A
	// timeout returns context.DeadlineExceeded and leaves the layer usable; a
	// cancel returns context.Canceled and drops the layer.
	Run(ctx context.Context, c Command) (Outcome, error)
	// Keep copies the changed planned files to the project and takes them out
	// of the layer.
	Keep(ctx context.Context, r KeepRequest) (Report, error)
	// Changed lists every path whose version waits in the layer, without .git.
	// It is quick and says nothing about what may be kept.
	Changed(ctx context.Context) (Changes, error)
	// Read returns the version of a file that waits in the layer. rel is
	// relative to the project root.
	Read(ctx context.Context, rel string) (File, error)
	// Stage puts a file into the layer, as if a command had written it. seen is
	// the version the caller edited; ErrMoved says there is another one now.
	Stage(ctx context.Context, rel string, seen File, data []byte) error
	// Lend reads waiting files for a question about a command with network that
	// needs them.
	Lend(ctx context.Context, paths []string) ([]Loan, error)
	// Preview reads everything the layer would bring to the project, planned or
	// not, and writes nothing. With extras, build output and what test commands
	// left are Extras, and in none of the other lists.
	Preview(ctx context.Context, extras bool) (Preview, error)
	// PackageLinks finds the links to another package in node_modules among the
	// chosen files and folders of a Preview. kept are those whose target will be
	// in the project with this choice; left are the others, with the reason. without is Selection.Without.
	PackageLinks(ctx context.Context, files, folders, without []string) (kept []string, left []Refusal, err error)
	// KeepAll copies what the user chose from a Preview: everything, or nothing
	// with the reasons in the report.
	KeepAll(ctx context.Context, s Selection) (Report, error)
	// Recheck runs a command again, offline, in a new layer that holds only the
	// chosen files, with an empty home and /tmp. The caches are those from
	// before this layer was opened. Nothing it writes stays. moved lists the
	// project files that changed while it ran.
	Recheck(ctx context.Context, c Check) (out Outcome, moved []string, err error)
	// Save copies what waits into memory, for a layer that gets lost. last is
	// the copy before, or nil; it saves reading files again.
	Save(ctx context.Context, last Saved) (Saved, error)
	// Fill puts files that another layer staged into this one, as if a file tool
	// had written them. A later version replaces an earlier one.
	Fill(ctx context.Context, files map[string]Put) error
	// SharePackages copies the installed packages that wait in this layer, and the
	// modules it downloaded, into the empty or missing folder dir, for
	// Turn.Packages of other layers. mark changes with them, and "" means that
	// there are none. With last as the mark nothing is copied.
	SharePackages(ctx context.Context, dir, last string) (mark string, err error)
	// Restore puts a copy into this fresh layer. A file that changed in the
	// project since is a conflict, as before.
	Restore(ctx context.Context, s Saved) error
	// Leftovers lists the changed files outside the plan. A new folder that
	// git ignores, or one of installed packages, is one entry. Tool caches are left out. The Packages sort what
	// is in folders of installed packages.
	Leftovers(ctx context.Context) ([]Entry, Packages, error)
	// KeepLeftovers copies the leftovers the user chose. Each name is a file,
	// a folder with everything below it, or "." for the files in the project
	// root. A folder with more than MaxFolderFiles is refused, unless it is one
	// Leftovers entry.
	KeepLeftovers(ctx context.Context, names []string, r KeepRequest) (Report, error)
	// RunGit runs approved git commands in a fresh layer over the real
	// project, where nothing but git itself runs: no hook, filter or shell. So
	// what it writes to .git is what git writes. ErrGitNeedsHost says that is
	// not possible. The caller must close the result.
	RunGit(ctx context.Context, c GitCommand) (Outcome, GitResult, error)
	// Sync makes the layer show the project's current version of the paths.
	// Every tool that writes a project file directly must call it.
	Sync(paths ...string) error
	// Close drops everything still staged.
	Close() error
}

// File is one file as Read finds it.
type File struct {
	// Staged says that the layer has its own version. When it is false, the
	// project's version counts and the other fields are empty.
	Staged bool
	// Exists is false when a command deleted the file.
	Exists bool
	Dir    bool
	Data   []byte
	Mode   os.FileMode
	// Path is where the staged file lies until the next command runs. For a folder
	// it is the one in Turn.Packages, if there is one, and Alone says that the
	// project's folder is not seen below it.
	Path  string
	Alone bool
	// Moved says that the project has another version now than the one that this
	// was made from.
	Moved bool
}

// Put is one file for Fill.
type Put struct {
	// Gone deletes the file.
	Gone bool
	Data []byte
	Mode os.FileMode
	// Was is the SHA-256 in hex of the project's version that this one was made
	// from, or "" when the project had none. When the project has another one now,
	// the file is a conflict, as after an edit of the user during a turn.
	Was string
}

// Loan is a waiting file that a command with network can get.
type Loan struct {
	// Change is what the user must see. Approval stands for this version.
	Change
	// Online is Waiting.Online: the user already let it come from outside.
	Online bool
	// Package says that it is also part of an installed package. There can be
	// thousands, so Change holds no text. Kind is what happened to it.
	Package bool
	Kind    Kind
	// Held is why it can run code later, or "".
	Held string
	// Runs says that the file may be executed.
	Runs bool
	// Refuse says why it cannot be given, or is "".
	Refuse string
}

// Saved is a copy of what waited in a layer.
type Saved interface {
	Len() int
	// Left are files that did not fit.
	Left() []string
}

// Preview is everything that waits in a layer, ready to be shown.
type Preview struct {
	// Offers can be kept. One with a Reason needs a yes of its own.
	Offers []Held
	// Folders are the entries of Kind Folder.
	Folders []Entry
	// Refused can never be kept.
	Refused []Refusal
	// Conflicts are files that also changed in the project.
	Conflicts []string
	// Extras are not kept without a yes to each. They are in none of the lists.
	Extras []Extra
	// Packages sort those of Offers and Folders that are in folders of installed
	// packages.
	Packages
	// Mark is Changes.Mark.
	Mark string
}

// Selection is what the user chose from a Preview.
type Selection struct {
	// Approved maps the path of each chosen offer to its Approval.
	Approved map[string]string
	Folders  []string
	// Without are parts of Folders that are left out, see Package.Paths.
	Without []string
	// Links are those PackageLinks keeps with them.
	Links []string
	Mark  string
	// Record is KeepRequest.Record. A change that has to be taken back is
	// recorded a second time, the other way round.
	Record func(Change) error
}

// Check is a command for Recheck.
type Check struct {
	Line string
	Dir  string
	// Files and Folders are paths of a Preview.
	Files, Folders []string
	// Without is Selection.Without.
	Without []string
	// Stays are paths of Packages.Stays. The command sees them as the turn left
	// them, though they are not copied.
	Stays []string
	// Links are those PackageLinks keeps with them. The others are not there.
	Links []string
	// Programs and Memory are those of Command.
	Programs map[string]string
	Memory   int64
	Out      io.Writer
}

// Changes is what waits in a layer.
type Changes struct {
	List []Waiting
	// Mark changes with every write to the project folder of the layer.
	Mark string
	// folders are those that hide the project's folder, or that could not be
	// looked into. What appears in them later was there before.
	folders []string
	// same are staged files that do not differ from the project's.
	same []Waiting
}

// Since compares with an older state of the same layer. other are the paths that
// waited then and wait in another version now, or not at all, and added those
// that did not wait then.
func (c Changes) Since(old Changes) (other, added []string) {
	then := make(map[string]Waiting, len(old.List))
	for _, w := range old.List {
		then[w.Path] = w
	}
	for _, w := range c.List {
		was, ok := then[w.Path]
		if !ok {
			added = append(added, w.Path)
		} else if was.Kind != w.Kind || was.stamp != w.stamp {
			other = append(other, w.Path)
		}
		delete(then, w.Path)
	}
	return append(other, slices.Sorted(maps.Keys(then))...), added
}

// Waiting is one path of Changes. A deleted folder is one path.
type Waiting struct {
	Path string
	// Kind is Added, Changed, Deleted, Linked or Special.
	Kind Kind
	// Online says that a command with network left it like this, without any of
	// the turn's own work in it. Fetched says so of a new file: another download
	// can replace it.
	Online, Fetched bool
	// stamp is the staged file.
	stamp fingerprint
}

// fingerprint identifies one version of a project file.
type fingerprint struct {
	exists           bool
	dev, ino         uint64
	size, mtim, ctim int64
}

// GitResult is what one RunGit changed. The files in .git and the files of the
// project are kept together or not at all: keeping only one side leaves a
// branch whose files belong to another one.
type GitResult interface {
	Changes() GitChanges
	// Keep copies the result to the project: everything, or nothing with the
	// reasons in the report. filesApproved is the user's yes to the changed
	// project files; it matters only when there are some.
	Keep(ctx context.Context, filesApproved bool, r KeepRequest) (Report, error)
	// Close drops what was not kept.
	Close() error
}

// GitChanges lists what a git command did.
type GitChanges struct {
	// Files are the project files it changed.
	Files []Entry
	// Dropped are git settings it changed. They are never kept.
	Dropped []string
	// Blocked says why nothing of it can be kept, or is "".
	Blocked string
}

// KeepRequest carries what copying needs from the caller.
type KeepRequest struct {
	// Record stores the snapshot and diff of a change. It runs before the file
	// is written; an error refuses the file. It is required.
	Record func(Change) error
	// Approved lists held files the user approved, by path, with the
	// Change.Approval the user saw. Anything else is held again.
	Approved map[string]string
	// Shown are held files that the question about all changes showed, in the
	// same form. A yes to it is enough for them. Approved stays nil then, until
	// the user was asked about the others.
	Shown map[string]string
	// Without are parts of the chosen folders that are left out.
	Without []string
	// Packages says that the user answered the question about the installed
	// packages: what is in Packages needs no other yes, except an odd lock file.
	Packages bool
	// known are the paths in Packages.
	known map[string]bool
}

// Change is one file going from the layer to the project.
type Change struct {
	// Path is relative to the project root.
	Path    string
	Existed bool
	Before  []byte
	After   []byte
	// Deleted removes the file; AfterHash is then empty.
	Deleted bool
	// AfterHash is the SHA-256 of After in hex.
	AfterHash string
	// Diff is the unified diff. It names what plain lines do not show: the
	// execute bit, an empty file, the final newline. Characters that can hide
	// text are written as <U+202E>.
	Diff string
	// Approval stands for the content, the mode and the kind of this change.
	Approval string
	// Link is the target when the file is a symbolic link.
	Link string
	// Files is above zero when Path is a new folder kept as a whole. AfterHash
	// is then its mark (see MarkFolder), and no content is stored.
	Files int
}

// Held is a change that needs its own yes: it can run code later, or its diff
// cannot be shown.
type Held struct {
	Change
	Reason string
	// Show is what the question about Reason shows instead of Diff, or "".
	Show string
	// Install says that a plain install left the file like this, and Other that
	// it is in Packages.Others. Only Preview sets them.
	Install, Other bool
	// Late says that Reason is only that the file can run code later. Such a
	// file needs no question of its own when the question about all changes
	// names it with that reason. A git hook, a link and a file with something
	// hidden are never Late.
	Late bool
	// Within is the new folder that this file is kept with, see Built.Odd.
	Within string
	// Extra says that it is one of Extra.Offers.
	Extra bool
}

// Refusal is a file that was not copied, with the reason.
type Refusal struct{ Path, Reason string }

// Report lists what one Keep did.
type Report struct {
	Kept    []Change
	Held    []Held
	Refused []Refusal
	// Links are links to another package in node_modules that were left out.
	Links []Refusal
	// Waiting are chosen folders and links that KeepLeftovers did not look at,
	// because they can point to a file in Held. Call it again with Approved,
	// also when nothing was approved.
	Waiting []string
}

// Kind says what happened to a leftover file.
type Kind string

const (
	Added   Kind = "new"
	Changed Kind = "changed"
	Deleted Kind = "deleted"
	Linked  Kind = "link"
	Special Kind = "special"
	// Folder is a new folder that git ignores, or a new one in a folder of
	// installed packages that git does not track. It is kept as a whole.
	Folder Kind = "folder"
)

// Entry is one changed file still in the layer.
type Entry struct {
	Path string
	Kind Kind
	// Never says the file may not be offered: git metadata, special files and
	// links that leave the project. Reason says why.
	Never bool
	// RunsCode says the file can run code later.
	RunsCode bool
	Reason   string
	// Files counts the files of a Folder.
	Files int
	// Version and Left are set by Preview for a Folder. Version changes with
	// every write to it, and Left is what a copy leaves out.
	Version string
	Left    []Refusal
	// Links counts the links to another package of the same node_modules, which
	// are among Files. PackageLinks says which of them can be kept.
	Links int
	links []folderItem
	// hide are parts that are left out without a word: tool caches, and what the
	// user did not agree to.
	hide []string
	// Packages says of a Folder that it holds installed packages, which need no
	// question about the folder. Installed and Others count its files there.
	Packages          bool
	Installed, Others int
	// Install and Other are those of Held, for a single file. Extra says that a
	// Folder is Extra.Entry.
	Install, Other, Extra bool
	// Built is set for a Folder of build output that needs no question of its
	// own: offline commands of this turn made every file in it.
	Built *Built
	// Group names the folder whose files are counted together with this one, when
	// it is not the top folder.
	Group string
}
