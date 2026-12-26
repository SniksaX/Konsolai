// Package gitenv keeps the git commands of tests in their own folders. A test
// package that runs git imports it only for its effect.
//
// Git sets GIT_DIR and more for its hooks. With them, "git -C <folder>" works on
// the repository of the hook and not on the one in the folder, so a test that
// runs in a hook would change the config, the index and the branch of the real
// repository.
package gitenv

import "os"

// Places are the variables that name a repository or a part of one.
var Places = []string{
	"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_PREFIX", "GIT_NAMESPACE", "GIT_SHALLOW_FILE", "GIT_GRAFT_FILE",
}

func init() {
	for _, name := range Places {
		_ = os.Unsetenv(name)
	}
}
