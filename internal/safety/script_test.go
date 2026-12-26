package safety

import "testing"

func TestSameScript(t *testing.T) {
	const dir = "/p"
	for _, same := range [][]string{
		{"bun scratch/check.tsx", "bun scratch/check.tsx 2>&1 | tail -30", `bun scratch/check.tsx; echo "exit=$?"`, "cd /p && bun scratch/check.tsx", "rm -f a && bun ./scratch/check.tsx",
			"timeout 20 bun scratch/check.tsx > out.txt 2>&1; cat out.txt", "DEBUG=1 bun run scratch/check.tsx --verbose", "time bun /p/scratch/check.tsx | head -5"},
		{"npm test", "npm test 2>&1 | tail -30", `CI=1 npm test; echo "exit=$?"`},
		{"npx tsx a.ts", "npx --yes tsx a.ts | cat"},
		{"./loop", "./loop 5 | tail -3"},
		{"python3 - <<'EOF'\nwhile True: pass\nEOF", "python3 - <<'EOF' 2>&1 | tail -5\nwhile True: pass\nEOF"},
		{"cat big | sort", "cat big | sort 2>/dev/null"},
	} {
		want := ReadScript(same[0], dir).Key
		for _, cmd := range same[1:] {
			if got := ReadScript(cmd, dir).Key; got != want {
				t.Errorf("%q: %q, want %q", cmd, got, want)
			}
		}
	}
	seen := map[string]string{}
	for _, cmd := range []string{"bun a.ts", "bun b.ts", "node a.ts", "npm test", "npm run build", "bun a.ts && bun b.ts", "python3 - <<E\n1\nE", "python3 - <<E\n2\nE", "cat big | sort"} {
		key := ReadScript(cmd, dir).Key
		if other := seen[key]; other != "" {
			t.Errorf("%q and %q are the same: %q", cmd, other, key)
		}
		seen[key] = cmd
	}
	if ReadScript("npm test", "/p/a").Key == ReadScript("npm test", "/p/b").Key || ReadScript("bun a/x.ts", dir).Key != ReadScript("bun x.ts", "/p/a").Key {
		t.Error("the folder does not count")
	}
}

func TestMayWrite(t *testing.T) {
	for cmd, want := range map[string]bool{
		"cat > a.ts <<'E'\n1\nE": true, "sed -i s/a/b/ x/a.ts": true, "echo 1 >> a.ts": true, "cp b.ts a.ts": true,
		"node a.ts": false, "cat a.ts": false, "sed -i s/a/b/ b.ts": false,
	} {
		if MayWrite(cmd, "/p/a.ts") != want {
			t.Errorf("%q: want %v", cmd, want)
		}
	}
}
