package safety

import "testing"

func TestIsCheck(t *testing.T) {
	for cmd, want := range map[string]bool{
		"go test ./...": true, "go vet ./... && go build ./...": true, "npm test": true,
		"python3 app.py": true, "./run.sh": true, "exit 3": true, "touch x && go test ./...": true, "FOO=1 cargo test": true,
		"ls": false, "cat a.txt": false, "echo tests passed": false, "git status": false, "git commit -m x": false, "sed -i s/a/b/ a.txt": false,
		"echo ok > result.txt": false, "mkdir -p out && touch out/x": false, "npm install": false, "curl -o x https://example.test": false,
		"npm ci && npm test": true, "npm ci && echo done": false,
		"python3 -m venv .venv && .venv/bin/pip install -r requirements.txt": false, "npm init -y && npm install x": false,
		"python3 -m venv .venv && .venv/bin/pip install pytest && .venv/bin/pytest": true,
		"python3 -m venv .venv": false, "go mod init example.org/x": false, "python3 -m venvs": true,
		// What comes after a check does not undo it.
		"npm test && npm audit": true, "go test ./... && go install ./cmd/app": true,
		"docker ps": false, "true": false, "": false, "exit 0": false, ":": false,
	} {
		if got := IsCheck(cmd); got != want {
			t.Errorf("%q: %v, want %v", cmd, got, want)
		}
	}
}

// A check counts only when its failure must reach the exit code.
func TestReadCheck(t *testing.T) {
	const (
		none   = "none"
		hidden = "hidden"
		shown  = "shown"
	)
	for want, cmds := range map[string][]string{
		shown: {
			"go test ./...", "  go test ./...\n", "go vet ./... && go test ./...", "go vet ./... &&\n  go test ./...", "go vet ./... && \\\n  go test ./...",
			"go test \\\n  ./...", "go test ./... 2>&1", "go test ./... > out.txt 2>&1", "go test ./... &> /dev/null", "go test ./... </dev/null", ">out go test", "go test>out",
			"go test -run 'A|B; C & D' ./...", `go test -run "A|B; C" ./...`, `go test -run A\|B`, "go test ./... # ok; true", "# first\ngo test ./...", "go test '#' ./...",
			"time go test ./...", "time -p go test", "timeout 60 go test ./...", "timeout -k 5 -s KILL 60s go test", "env -u X A=b go test", "nice -n 5 go test", "nice -10 go test",
			"exec go test ./...", "command go test", "nohup go test", "stdbuf -oL go test", "sudo -u ada go test", "xvfb-run -a npm test",
			"bash -c 'go test ./...'", "bash -lc 'go vet ./... && go test ./...'", "sh -ec \"go test ./...\"", "timeout 9 bash -c 'go test'", "bash -o pipefail -c 'go test'",
			"taskset -c 0 make test", "taskset 1 ./t", "flock l ./t", "flock -n l -c './t'", "bun exec './t'", "bun test", "bash -oc pipefail 'go test'", "bash -co pipefail 'go test'", "npm run test --if-present=false",
			"timeout --kill-after 5 60 go test", "timeout --signal KILL 60 go test", "timeout -vk 5 60 go test", "nice --adjustment 5 go test", "env --unset X go test", "env -iu X go test", "timeout --foreground 60 make test",
			"ctest -V", "pytest -v", "make version", "npm run test", "./code .", "cargo test -v",
			"bash run.sh", "sh -x ./t.sh", "bash -n run.sh", "uv run pytest", "uv run bash -c 'pytest -q'", "npx jest", "npx -c 'jest --ci'",
			"python3 - <<'EOF'\nimport a; a.b() || c\nEOF", "python3 - <<-EOF\n\tx\n\tEOF\n", "cat > t.go <<'EOF' && go test ./...\npackage a; x || y\nEOF",
			"python3 <<< 'print(1)'", "test -f go.mod && go test ./...", "[ -f go.mod ] && go test", ". .venv/bin/activate && pytest", "set -e && go test", "set -euo pipefail && go test",
			"export A=1 && go test", "make -j4 test", "make -k test", "make -C sub test", "go test $((1+1))", "go test $PKGS", "go test ${PKGS}", "find . -name x && go test", "exit 3",
			"go test -c", "bash -c 'go test $PKGS'", "npm run build",
			// A script of the project may have the name of a builtin or a tool.
			"script/test", "./script/test -v", "cd . && ./script/test", "bin/test", "./test", "$PWD/script/test", "./ping", "./script/find . -exec x", "time ./watch", "/usr/bin/time go test",
			"go test -run 'TestA|curl|TestB' ./...", "go test -run 'TestTools/(curl|wget|ssh)' ./...", "go test -run 'a; npm install' ./...", "npm -w add test", "npm --workspace add test", "go -C get test ./...",
			"npx --call='jest --ci'", "npm exec --call=jest", "make --keep-going test", "make --trace test", "MAKEFLAGS=-j8 make test", "export MAKEFLAGS='-j 4 -k' && make test",
			`go test "${PKGS}"`, `go test "${PKGS:-./...}"`, `go test "${A:-${B}}" ./...`, "go test ${PKGS:-./...}", "go test ${X#'\"'}", "$GOPATH/bin/staticcheck ./...", `"$VENV/bin/python" -m pytest`, "~/go/bin/staticcheck ./...",
			"shopt -s nullglob && go test", "cargo test list", "mvn test -DskipTests=false", "go test ./... -args -n 5",
			// The project's own program has to start for its help.
			"python3 app.py --help", "node cli.js --version", "./cli.py --help", "go run . --help", "go run ./cmd/app --version", "go run main.go --help", "cargo run -- --help", "uv run app.py --help", "git diff --exit-code && go test",
			// The line runs with pipefail, so this pipe hides nothing.
			"go test ./... | tail -20", "go test ./... 2>&1 | tail -5", "pytest -q | tail -5", "npm run test 2>&1 | tail -n 20", "go test 2>&1|tail -5", "go test | tail -5\n", "go vet ./... 2>&1 | tail -20 && go test ./... 2>&1 | tail -20",
			"go vet | tail -5 &&\n go test", "npm ci 2>&1 | tail -3 && npm test", ". .venv/bin/activate && pytest | tail -5", "set -euo pipefail && go test | tail -5", "set -e -o pipefail && go test | tail -5", "time go test | tail -5",
			"python3 - <<'EOF' | tail -5\nimport a\nEOF", "bash -c 'go test' | tail -5", "go test -run 'a | tail' | tail -5",
		},
		hidden: {
			// From the attack.
			"go test ./... || true", "go test ./...; echo done", "go test ./...; exit 0", "! go test ./...", "npm test & wait",
			"if go test ./...; then echo ok; fi", "bash -c 'go test; true'",
			"flock l -c './t; true'", "flock -w 5 l --command './t; true'", "bun exec './t; true'", "bash -oc pipefail './t; true'", "bash -oc noexec './t'", "flock l make -i test",
			"taskset -c 0 make -i test", "make --eval '.IGNORE:' test", "make --eval='.IGNORE:' test", "make --ev='.IGNORE:' test", "make -E '.IGNORE:' test", "npm run nope --if-present=true",
			// And their relatives.
			"go test |& cat", "make check 2>&1 | grep FAIL", "go test ./... &", "npm test&", "go test ./...\ntrue", "go test\n\necho ok",
			"go test ||\n true", "go test ./... && echo ok || echo bad", "(go test ./...; true)", "(go test ./...)", "{ go test; true; }", "time ! go test", "while ! go test; do sleep 1; done",
			"until go test; do :; done", "for p in a b; do go test ./$p; done", "case x in x) go test;; esac", "f() { go test; true; }; f", "function f { go test; }",
			"echo $(go test ./...)", "echo `go test ./...`", `echo "$(go test ./...)"`, `test -n "$(go test ./...)"`, "X=$(go test ./...)", "cat <(go test ./...)", "go test > >(cat)",
			"go test ./... $(true)", "trap 'exit 0' EXIT && go test", "exit 0 && go test", "exec true && go test", "exec go vet && go test", "set -n && go test", "set -o noexec && go test",
			"kill $$ && go test", "hash -p /bin/true go && go test", "alias go=true && go test",
			"bash -c 'go test' || true", "bash -c \"go test; true\"", "bash -c \"go test $X\"", "bash -c \"go test `x`\"", "bash -lc 'go test | cat'", "sh -c 'sh -c \"go test; true\"'", "bash -nc 'go test'",
			"bash -o noexec -c 'go test'", "timeout 60 bash -c 'go test; true'", "env A=1 sh -c 'go test || :'", "/bin/bash -c 'go test; :'", "bash <<EOF\ngo test\ntrue\nEOF", "bash <<< 'go test; true'",
			"uv run bash -c 'pytest; true'", "busybox sh -c 'go test; true'", "npx -c 'jest; true'", "eval 'go test; true'", "eval go test", "env -S 'go test'", "xargs go test", "echo ./... | xargs go test",
			"find . -name '*_test.go' -exec go test {} +", `find . -exec go test {} \;`, "setsid go test", "script -c 'go test' /dev/null", "coproc go test",
			"ruff check --exit-zero .", "pylint --exit-zero a", "golangci-lint run --issues-exit-code=0", "make -i test", "make -ki test", "make --ignore-errors test", "mvn test -Dmaven.test.failure.ignore=true",
			"npm run test --if-present", "go mod download; go test ./...", "python3 app.py & sleep 1; curl -s localhost:8000/health", "go test ./... $'\\n'", "go test 'x", "go test \"x", "go test\r true",
			"npx --call='jest; true'", "npm exec --call='jest; true'", "npm exec -c='jest || true'", "/opt/x/bash -c 'go test; true'",
			"timeout --kill-after 5 60 make -i test", "timeout --sig KILL 60 make -i test", "env --unset X make -i test", "env -iu X make -i test", "nice --adjustment 5 make -i test", "timeout --kill-after 5 60 bash -c 'go test; true'",
			"gofmt -l .", "gofmt -d . && go test", "goimports -l .",
			"make --touch test", "make --question test", "make --tou test", "make --ignore-err test", "MAKEFLAGS=-i make test", "MAKEFLAGS=i make test", "make test MAKEFLAGS=-i", "GNUMAKEFLAGS=-i make test",
			"env MAKEFLAGS=-i make test", "export MAKEFLAGS=-i && make test", "MAKEFLAGS+=-i make test", "MAKEFLAGS=$X make test",
			`go test "${X#'"'}" || true #'`, `go test "${X#${Y}'"'}" || true #'`, `go test "${X#\}'"'}" || true #'`, "go test ${X:- #} || true", "go test ${X:-'}' #} || true", "go test ${X:->#} || true", "go test ${X:-&&#} || true",
			`test -z "${ exit 0; }" && go test`, "test -z ${ exit 0; } && go test", "E=exit && $E 0 && go test", `E=exit && "$E" 0 && go test`, "E=exit/x && ${E%/x} 0 && go test", "{exit,0} && go test", "time $E go test", "env $E go test",
			"shopt -so noexec && go test", "shopt -s -o noexec && go test",
			// Only "| tail" with a line count is read, and only at the end of a command.
			"go test | tail -20; true", "go test | tail -20 || true", "go test | tail -f", "go test | tail file", "go test | tail -5 file", "go test | head -5", "go test | tail -5 | cat", "go test | tail -5 | tail -2",
			"go test | cat | tail -5", "go test | tail", "go test | tail -c 5", "go test | tail -n +5", "go test | tail -n20", "go test | tail --lines=5", "go test | tail --lines 5", "go test | tail -0", "go test | tail -$N", "go test | tail '-5'",
			"go test |& tail -5", "go test || tail -5", "go test | tail -5 &", "go test | tail -5 > x", "go test | tail -5 2>&1", "go test | tail -5\ntrue", "go test | /usr/bin/tail -5", "go test | tee x | tail -5", "go test | grep x | tail -5",
			"! go test | tail -5", "(go test | tail -5)", "{ go test | tail -5; }", "echo $(go test | tail -5)", "if go test | tail -5; then echo; fi", "go test | tail -5 && go vet ./... || true", "go test; go vet | tail -5", "go test | tail -5 -f",
			// Without pipefail the pipe hides the failure.
			"bash -c 'go test | tail -5'", "sh -c 'go test 2>&1 | tail -5'", "flock l -c './t | tail -5'", "npx -c 'jest | tail -5'",
			"set +o pipefail && go test | tail -5", "set +o pipefail && go test | tail -5 && true", "set -e +o pipefail && go test | tail -5", "command set +o pipefail && go test | tail -5", "builtin set +o pipefail && go test | tail -5",
			"set $X && go test | tail -5", "set +euo pipefail && go test | tail -5", "shopt -uo pipefail && go test | tail -5", "shopt -u -o pipefail && go test | tail -5", "go test | tail -5 && set +o pipefail && go vet | tail -5",
		},
		none: {
			"", "ls", "ls | head", "echo tests passed; exit 0", "bash -c 'echo tests passed'", "bash -c \"echo 'go test ok'\"", "echo go test ./... | cat", "cat <<EOF > a.sh\ngo test ./...; true\nEOF",
			"cat > a.sh <<'EOF'\ngo test ./...\nEOF\nchmod +x a.sh", "git commit -m 'go test; true'", "xargs rm < list", "find . -exec rm {} +", "trap 'x' EXIT", "exit 0", "exit", "timeout 5 ls", "timeout 60 npm install",
			"time sleep 1", "echo $((1+1)) > n.txt", "[ -f a ] || touch a", "test -f a || exit 1", "mkdir -p a; cd a", "for f in a b; do rm $f; done", "env FOO=1 cat a", "command -v go || echo no", "A=1", "&&", "|", "((", "'",
			"/usr/bin/test -f a", "npm --prefix web install", "npm -w web install", "go -C a get x", "FOO=1 npm install x", "python3 -m pip install 'x; y'", "ping -c 1 localhost", "export MAKEFLAGS=-i",
			"gofmt -w .", "node -v", "php -v", "gcc -v", "make -v", "go version", "go help test", "npm run", "npm pkg get name", "npm version patch", "npm prune", "xxd a", "code .", "mktemp", "less a", "openssl version",
			"pytest --version", "./pytest --version", ".venv/bin/pytest --version", "python3 -m pytest --version", "python3 -m pytest a.py --version", "npx jest --version", "uv run pytest --version", "timeout 5 jest --version", "pytest --help", "npm test -- --help", "make --version", "bash --version",
		},
	} {
		for _, cmd := range cmds {
			c := ReadCheck(cmd)
			got := none
			if c.Runs {
				got = hidden
				if c.Shown {
					got = shown
				}
			}
			if got != want {
				t.Errorf("%q: %s, want %s", cmd, got, want)
			}
			if IsCheck(cmd) != (want == shown) {
				t.Errorf("%q: IsCheck %v", cmd, !(want == shown))
			}
		}
	}
	for cmd, want := range map[string][2]bool{ // Lists, ToFile
		"go test ./...": {}, "go test ./... 2>&1": {}, "go test 2>&1 >&2": {}, "go test > /dev/null": {false, true}, "go test &>x": {false, true}, "go test 2>err": {false, true}, "go test >>x": {false, true},
		"bash -c 'go test >x'": {false, true}, "go vet ./... >/dev/null && go test": {false, true}, "go test -c": {true, false}, "go test -c ./a && go test ./a": {}, "go test -list .": {true, false},
		"pytest --collect-only": {true, false}, "pytest --co -q": {true, false}, "cargo test --no-run": {true, false}, "make -n test": {true, false}, "make -nj4 test": {true, false},
		"jest --listTests": {true, false}, "ctest -N": {true, false}, "mvn package -DskipTests": {true, false}, "ls > x": {false, true},
		"cargo test list": {}, "cargo nextest list": {true, false}, "cargo nextest run list": {}, "cargo test -- --list": {true, false}, "mvn test -DskipTests=false": {}, "mvn test -DskipTests=true": {true, false},
		"go test ./... -args -n 5": {}, "go test -n ./... -args x": {true, false}, "make --just test": {true, false}, "npx playwright test --list": {true, false}, "npx playwright@1.50.0 test --list": {true, false},
		"playwright test --list": {true, false}, "npx playwright test": {}, "npx vitest list": {true, false}, "npx vitest run list": {}, "./tasks --list": {},
	} {
		if c := ReadCheck(cmd); c.Lists != want[0] || c.ToFile != want[1] {
			t.Errorf("%q: %+v", cmd, c)
		}
	}
}

func TestReadCheckTail(t *testing.T) {
	for cmd, want := range map[string]int{
		"go test": 0, "go test | tail -20": 20, "go test 2>&1 | tail -n 7": 7, "go vet | tail -20 && go test | tail -5": 5, "go vet | tail -5 && go test": 5, "go vet | tail -5 && go test | tail -20": 5, "echo $(ls | tail -5)": 0, "go test | tail -f": 0, "bash -c 'go test | tail -5'": 0,
	} {
		if got := ReadCheck(cmd).Tail; got != want {
			t.Errorf("%q: %d, want %d", cmd, got, want)
		}
	}
}

func FuzzReadCheck(f *testing.F) {
	for _, s := range []string{"a && b", "a <<E\nx\nE", "$((1))", "`a`", "\"$(a \"b\")\"", "((", "a\\", "a | tail -5 && b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, cmd string) { ReadCheck(cmd) })
}

func TestWritesGit(t *testing.T) {
	for cmd, want := range map[string]bool{
		"git status": false, "git diff | head": false, "git log --oneline": false, "ls; git show HEAD": false, "echo git commit": false,
		"git commit -m x": true, "git add . && git commit -m x": true, "make && git commit -m x | cat": true, "git checkout -b x": true,
		"git stash": true, "git push": true, "git branch new": true,
	} {
		if got := WritesGit(cmd); got != want {
			t.Errorf("%q: %v, want %v", cmd, got, want)
		}
	}
}
