package interaction

// Review holds the facts of the question at the end of a try-first turn, for a
// frontend that draws them. The text in Detail says the same. Names, commands
// and output are already safe to show: hidden characters in them are marked.
type Review struct {
	// Stopped says why the turn stopped early, or is "".
	Stopped string `json:"stopped,omitempty"`
	// Part says what is ready while the turn still works on the rest, or is "". Then no
	// answer throws work away.
	Part string `json:"part,omitempty"`
	// SameAgain says that it stopped the same way as before the last "go on", so
	// that going on again is no good answer.
	SameAgain bool `json:"same_again,omitempty"`
	// NotWhole says of a turn that stopped early that nobody checked the whole,
	// or is "".
	NotWhole string `json:"not_whole,omitempty"`
	// ByUser says that the user stopped it, and is asked about the work so far.
	ByUser bool `json:"by_user,omitempty"`
	// Problem says why the last yes copied nothing, or is "".
	Problem string `json:"problem,omitempty"`
	// Check is nil when nothing was tested. NotTested then says why.
	Check     *ReviewCheck `json:"check,omitempty"`
	NotTested string       `json:"not_tested,omitempty"`
	// Look is nil when no change touched a page.
	Look *ReviewLook `json:"look,omitempty"`
	// Files are in the order of the text, without those of installed packages.
	Files []ReviewFile `json:"files,omitempty"`
	// Extras are not kept unless the user names their numbers, which count from
	// 1: folders of build output, and what test commands left. Their files are not
	// in Files.
	Extras []ReviewExtra `json:"extras,omitempty"`
	// ExtraDiff holds the diffs of these files as far as there is room, for a
	// frontend that opens one file at a time. The text has only one line for each.
	ExtraDiff string `json:"-"`

	Installs []ReviewInstall `json:"installs,omitempty"`
	// Parts are other new things in folders of packages, by reason. The user
	// approved them.
	Parts []ReviewParts `json:"parts,omitempty"`
	// Locks are lock files that another command with network left.
	Locks []ReviewItem `json:"locks,omitempty"`
	// Stays are folders of packages that are not copied.
	Stays []ReviewStay `json:"stays,omitempty"`
	// LeftOut are tool caches, and links whose target is not in the project.
	LeftOut []ReviewItem `json:"left_out,omitempty"`
	// Links says how many of the kept things are links to other packages, or is
	// "".
	Links string `json:"links,omitempty"`
	// Refused are never kept, with the reason. RefusedParts are those in folders
	// of packages.
	Refused      []ReviewItem  `json:"refused,omitempty"`
	RefusedParts []ReviewParts `json:"refused_parts,omitempty"`
	// Conflicts also changed in the project, so nothing can be copied.
	Conflicts []string `json:"conflicts,omitempty"`
	// Commands are the last result of each command of the turn.
	Commands []ReviewCommand `json:"commands,omitempty"`
	// Size names what a yes keeps, such as "3 files" and "35 packages".
	Size []string `json:"size,omitempty"`
	// Added and Removed are lines of Files. Packages counts the installed ones.
	Added    int `json:"added"`
	Removed  int `json:"removed"`
	Packages int `json:"packages"`
}

// The results of a ReviewCheck.
const (
	CheckOK      = "passed"
	CheckFailed  = "failed"
	CheckUnclear = "unclear"
)

// CheckFailedBefore is what the line of a passed check says about FailedBefore.
const CheckFailedBefore = "it failed earlier in this turn"

// ReviewCheck is the check of the turn.
type ReviewCheck struct {
	Command string `json:"command"`
	// Folder is where it ran when that is not the folder the user started in.
	Folder string `json:"folder,omitempty"`
	// Again says that it ran again on exactly the files of the question.
	// Otherwise Why says why it did not.
	Again bool   `json:"again"`
	Why   string `json:"why,omitempty"`
	// Result is passed, failed or unclear. Only a check that ran again and shows
	// that something passed is passed.
	Result string `json:"result"`
	// Text says in words how it ended.
	Text string `json:"text"`
	Exit int    `json:"exit"`
	// FailedBefore says that the same command failed earlier in this turn. It
	// is only set on a check that passed.
	FailedBefore bool  `json:"failed_before,omitempty"`
	Millis       int64 `json:"millis,omitempty"`
	// Output holds the last lines, without colors.
	Output string `json:"output,omitempty"`
	// Notes are sentences that weaken the result.
	Notes []string `json:"notes,omitempty"`
}

// ReviewLook says what Konsolai saw when it opened the page of the changes in a
// browser, or why nobody looked. Texts of the page are in quotes.
type ReviewLook struct {
	// Why says why nobody looked, or is "". Output is then the end of what the
	// app wrote.
	Why    string `json:"why,omitempty"`
	Output string `json:"output,omitempty"`
	// Page is the address in the app.
	Page string `json:"page,omitempty"`
	// Found is what can be wrong. Notes are sentences about what was not checked
	// and what the model got.
	Found  []string     `json:"found,omitempty"`
	Notes  []string     `json:"notes,omitempty"`
	Views  []ReviewView `json:"views,omitempty"`
	Millis int64        `json:"millis,omitempty"`
}

// ReviewView is the page on one screen.
type ReviewView struct {
	Name string `json:"name"`
	// Width is that of the screen.
	Width int `json:"width"`
	// Hash names the picture, or is "" without one. PictureWidth and
	// PictureHeight are its pixels. The bytes are for the frontend on this
	// machine alone and are never stored.
	Hash          string `json:"hash,omitempty"`
	PictureWidth  int    `json:"picture_width,omitempty"`
	PictureHeight int    `json:"picture_height,omitempty"`
	Picture       []byte `json:"-"`
}

// ReviewFile is one file of a question.
type ReviewFile struct {
	Path string `json:"path"`
	// Kind is changed, new, deleted or link, and packages for a folder of
	// installed packages that a command gets.
	Kind    string `json:"kind"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	// Files is above zero for a folder, which has no diff. Deleted are those
	// that are gone from it.
	Files   int  `json:"files,omitempty"`
	Deleted int  `json:"deleted,omitempty"`
	Test    bool `json:"test,omitempty"`
	// Approved says that the user already said yes to this file alone.
	Approved bool `json:"approved,omitempty"`
	// RunsLater says that it runs or steers something later.
	RunsLater bool `json:"runs_later,omitempty"`
	// Matters says in short words why the user should look at this file first,
	// such as "can run code later, 808 lines", or is "". The same yes keeps it.
	// These files come first.
	Matters string `json:"matters,omitempty"`
	// Why is the reason that it needs a yes of its own, or "". Without Approved
	// that yes is still missing.
	Why string `json:"why,omitempty"`
	// Scripts says what of it can run with network, or is "".
	Scripts string `json:"scripts,omitempty"`
	// Hidden says why its diff is not in the question, or is "".
	Hidden string `json:"hidden,omitempty"`
}

// ReviewExtra is one folder of build output, or what test commands left.
type ReviewExtra struct {
	// Folder is its name in the text.
	Folder string `json:"folder"`
	// Tests says that it is what test commands left. Then Names has every file.
	Tests bool `json:"tests,omitempty"`
	Files int  `json:"files"`
	// NoDiff counts the files that no diff can show, and Left those that cannot be
	// copied and are not in Files.
	NoDiff int `json:"no_diff,omitempty"`
	Left   int `json:"left,omitempty"`
	// Command made it, on one line. Network says that it had network.
	Command string `json:"command"`
	Network bool   `json:"network,omitempty"`
	// Names are the paths of the files in the project, of a large folder only the
	// first ones.
	Names []string `json:"names,omitempty"`
	// Ignored says that git ignores the folder.
	Ignored bool `json:"ignored,omitempty"`
}

// ReviewInstall is what one approved install brought. The numbers are those of
// all its Folders.
type ReviewInstall struct {
	Command  string `json:"command"`
	Packages int    `json:"packages"`
	Files    int    `json:"files"`
	Programs int    `json:"programs"`
	Replaced int    `json:"replaced,omitempty"`
	Deleted  int    `json:"deleted,omitempty"`
	// Folders has the numbers of each folder.
	Folders []ReviewFolder `json:"folders,omitempty"`
	Lock    []ReviewItem   `json:"lock,omitempty"`
}

// ReviewFolder counts for one folder of installed packages. Old packages were
// there before: Replaced and Deleted are files of them.
type ReviewFolder struct {
	Path     string `json:"path"`
	Packages int    `json:"packages"`
	Files    int    `json:"files"`
	Programs int    `json:"programs"`
	Old      int    `json:"old,omitempty"`
	Replaced int    `json:"replaced,omitempty"`
	Deleted  int    `json:"deleted,omitempty"`
}

// ReviewParts are things in folders of packages with the same reason.
type ReviewParts struct {
	Why string `json:"why"`
	// What counts them. With one name it counts the files of that one.
	What  string   `json:"what"`
	Names []string `json:"names,omitempty"`
}

// ReviewItem is a name with a sentence about it.
type ReviewItem struct {
	Path string `json:"path"`
	Text string `json:"text,omitempty"`
	// Added and Removed are lines, for a lock file with a diff.
	Added    int  `json:"added,omitempty"`
	Removed  int  `json:"removed,omitempty"`
	Approved bool `json:"approved,omitempty"`
}

// ReviewStay is a folder of packages that stays as it is.
type ReviewStay struct {
	Path string `json:"path"`
	Why  string `json:"why"`
	// Text says the same in whole sentences, with what it means.
	Text string `json:"text"`
	// Command brings the new packages after a yes.
	Command string `json:"command"`
}

// Where a command ran.
const (
	PlaceSealed  = "sealed"
	PlaceNetwork = "network"
	PlaceHost    = "host"
)

// ReviewCommand is the last result of one command of the turn.
type ReviewCommand struct {
	Command string `json:"command"`
	// Place is sealed, network or host.
	Place string `json:"place"`
	Exit  int    `json:"exit"`
	// NoExit says that the exit code is unknown.
	NoExit bool `json:"no_exit,omitempty"`
	// Note says what the exit code does not.
	Note string `json:"note,omitempty"`
	// Partly says that it ran without these changes or some of them, so that it
	// is no check of them.
	Partly bool `json:"partly,omitempty"`
}

// NoEnvFiles starts the note about the files with keys that a plain install does
// not see.
const NoEnvFiles = "It cannot read "

// RealGit is the note of a git command with network that needs the remotes of
// the project.
const RealGit = "Git uses the project's own settings for it, with any password for the remote. The model does not see them."

// InstallWaits is the note of an install whose result is one line of the last
// question.
const InstallWaits = "The last question of this turn covers what it installs, in one line."

// Access holds the facts of a HostCommand question.
type Access struct {
	Command string `json:"command"`
	// Folder is where it runs when that is not the folder the user started in.
	Folder string `json:"folder,omitempty"`
	// Network says that it gets the network, and Host that it runs outside the
	// sandbox. NoSandbox says that this machine or this project has none.
	Network   bool `json:"network,omitempty"`
	Host      bool `json:"host,omitempty"`
	NoSandbox bool `json:"no_sandbox,omitempty"`
	// InstallScripts says that it can run scripts of the packages it installs.
	InstallScripts bool `json:"install_scripts,omitempty"`
	// Why is the reason for Host.
	Why string `json:"why,omitempty"`
	// Notes are more sentences the user must know.
	Notes []string `json:"notes,omitempty"`
	// Lent are the waiting files that it gets.
	Lent []ReviewFile `json:"lent,omitempty"`
	// Unseen are waiting changes that it does not see. Downloads are files of
	// earlier downloads that it does not see and can replace.
	Unseen    []string `json:"unseen,omitempty"`
	Downloads []string `json:"downloads,omitempty"`
}
