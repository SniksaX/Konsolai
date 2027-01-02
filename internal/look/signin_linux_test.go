package look

import (
	"slices"
	"testing"
)

// shopServer has its list behind a sign-in, as a form or with a script.
const shopServer = `
import http.server, urllib.parse
HEAD = '<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Shop</title></head><body>'
FORM = HEAD + '<h1>Sign in</h1><form method="post" action="/login"><input type="search" name="q"><input type="email" name="user"><input type="password" name="password"><button>Go</button></form></body></html>'
APP = HEAD + '''<h1>Sign in</h1><div><input id="u"><input id="p" type="password"><button id="go" disabled>Go</button></div><script>
const u = document.getElementById("u"), p = document.getElementById("p"), go = document.getElementById("go");
p.addEventListener("input", () => { go.disabled = !u.value || !p.value; });
go.onclick = async () => { const r = await fetch("/login", { method: "POST", body: new URLSearchParams({ user: u.value, password: p.value }) }); if (r.ok) document.body.innerHTML = "<h1>Welcome</h1>"; };
</script></body></html>'''
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def say(self, code, text, **more):
        self.send_response(code); self.send_header("Content-Type", "text/html")
        for k, v in more.items(): self.send_header(k.replace("_", "-"), v)
        self.end_headers(); self.wfile.write(text.encode())
    def do_GET(self):
        if self.path == "/orders":
            if "ok=1" in (self.headers.get("Cookie") or ""): self.say(200, HEAD + '<h1>Orders</h1><div id="card" class="a b"><button>Pay now</button></div></body></html>')
            else: self.say(302, "", Location="/login")
        else: self.say(200, APP if self.path == "/app" else HEAD + "<h1>Plain</h1></body></html>" if self.path == "/plain" else FORM)
    def do_POST(self):
        got = urllib.parse.parse_qs(self.rfile.read(int(self.headers["Content-Length"])).decode())
        if got.get("user") == ["ada@test"] and got.get("password") == ["it's \"fine\""]: self.say(302, "", Location="/", Set_Cookie="ok=1")
        else: self.say(401, FORM)
http.server.ThreadingHTTPServer(("127.0.0.1", 8123), H).serve_forever()
`

// The page behind the sign-in is seen with the test account, and a wrong password is told.
func TestSignIn(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ page, password, at string }{
		"form":    {"/login", `it's "fine"`, "/orders"},
		"script":  {"/app", `it's "fine"`, "/orders"},
		"wrong":   {"/login", "no", "/login"},
		"no form": {"/plain", `it's "fine"`, "/login"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := Job{Start: "python3 server.py", Port: 8123, Path: "/orders", Login: &Login{Path: c.page, User: "ada@test", Password: c.password}}
			r := try(t, plain(t), map[string]string{"server.py": shopServer}, job)
			v := firstOf(t, r)
			if v.URL != c.at {
				t.Errorf("it stands at %s", v.URL)
			}
			if name == "wrong" {
				want(t, r, "The sign-in with the test account did not work", "status 401", "still asks for a password")
				return
			}
			if name == "no form" {
				want(t, r, "The sign-in with the test account did not work", "the page has no field for a password")
				return
			}
			want(t, r, "Nothing wrong was found.")
			at := slices.IndexFunc(v.Parts, func(p Part) bool { return p.Element == "button" && p.Text == "Pay now" })
			card := slices.IndexFunc(v.Parts, func(p Part) bool { return p.Name == "#card" })
			if at < 0 || card < 0 || card > at || v.Parts[at].Width < 20 || v.Parts[card].Width < v.Parts[at].Width {
				t.Errorf("the parts are %+v", v.Parts)
			}
		})
	}
}
