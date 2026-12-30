package intent

import (
	"regexp"
	"strings"
)

// The parts of the sentences that ask to wait for a yes, in the form of fold.
const (
	waitYes = `(?:(?:explicit|clear|final|written|full) )?(?:confirmation|approval|permission|okay|ok|go[- ]ahead|go|green light|yes|agreement|consent|validation|sign[- ]?off|answers?|reply|response|feedback|decision|review)\b`
	// What the user does when they agree, after "I" or "me to".
	waitSay = `(?:(?:have|had|did|can|could|will|explicitly|clearly|finally|first|really|do|am|'ve|'m) ?)*(?:confirm|approve|agree|accept|validate|review|check|answer|repl(?:y|ied)|respond|allow|ok\b|okay|say|said|give|gave|given|tell|told|read|happy|fine|sign)\w*`
	// Any code at all. Something with a name of its own, such as the server or
	// one table, is only a part of the work.
	waitObject = `(?:(?:any|a|one|the|this|some|single|new|real|actual|source|production|more|line|lines|of|your|its|first) )*(?:code|coding|codebase|files?|anything|something|changes?|edits?|implementation|app|application|project|program|repo|repository|work|it)\b`
	waitEnd    = `(?: *(?:$|[,:;()]| - )| (?:until|till|before|unless|without|yet|now|and|or|please|for|once|after|when|only|on)\b)`
	waitWork   = `(?:(?:you|we) )?(?:(?:to|actually|really|even|ever) )*(?:` +
		`(?:cod(?:e|ing)|implement(?:ing|ation)?|build(?:ing)?|develop(?:ing|ment)?|programming)\b` +
		`|(?:start(?:ing)?|begin(?:ning)?|proceed(?:ing)?|continu(?:e|ing)|go(?:ing)? (?:on|further|ahead))\b(?:` + waitEnd + `| (?:to |with |on )*(?:(?:the|any) )*(?:cod(?:e|ing)|writ(?:e|ing)|implement\w*|build(?:ing)?|develop\w*|work|anything|changes?|chang(?:e|ing))\b)` +
		`|(?:writ(?:e|ing)|creat(?:e|ing)|chang(?:e|ing)|edit(?:ing)?|modify(?:ing)?|touch(?:ing)?|generat(?:e|ing)|mak(?:e|ing)|add(?:ing)?|do(?:ing)?|produc(?:e|ing)) ` + waitObject +
		`|(?:any|the|a single line of|a line of) (?:code|coding|changes?|files?|implementation|work)\b)`

	waitOui  = `(?:confirmation|validation|accord|feu vert|ok|go|reponses?|retour|approbation|autorisation|aval|permission|oui|decision|avis)\b`
	waitJe   = `\bj(?:e |')(?:(?:ne |n'|te |t'|vous |l'|le |la |ai |aie |pas |donne |sois ))*(?:confirm|valid|approuv|dis|dit|donn|repond|accept|accord|verifi|relu|relis|lu\b|ok\b|d'accord)`
	waitDire = `(?:(?:ma|mon|mes) ` + waitOui + `|` + waitJe + `)`
	waitCode = `(?:coder|code\b|ecrire|d'ecrire|commencer|implementer|developper|construire|demarrer(?: *(?:$|[,:;]))|(?:creer|modifier|toucher|changer|generer|faire) (?:(?:a |de |d'|du |des |le |les |un |quoi que |aucun |n'importe |quelque ))*(?:quoi|code|fichiers?|chose|ce soit|projet|changements?|modifications?)|(?:toute? |la moindre |une )?(?:modification|implementation|changement|ligne de code|code)\b)`
)

// waitRule is one way to ask for it. Its first group is the word that asks.
type waitRule struct {
	re *regexp.Regexp
	// alone is a sentence that does not name the code, so it must not be about
	// what the app does.
	alone bool
}

func waitRe(parts ...string) *regexp.Regexp { return regexp.MustCompile(strings.Join(parts, "")) }

var waitRules = []waitRule{
	// Then wait for my confirmation. Stop there and wait until I approve.
	{re: waitRe(`\b(wait|hold on|hold off) (?:(?:here|there|then|always|first) )?(?:for my `, waitYes, `|(?:until|till) (?:i|you (?:have|get) my)\b ?(?:`, waitSay, `|`, waitYes, `)|for me to `, waitSay, `)`), alone: true},
	// Wait for confirmation before writing any code.
	{re: waitRe(`\b(wait|ask me|ask for|check with me|confirm with me)\b[^.]{0,60}?\bbefore `, waitWork)},
	{re: waitRe(`\b(get|have|need|obtain|require|want) (?:my|to give (?:you )?my) `, waitYes, `[^.]{0,40}?\bbefore `, waitWork)},
	// Before you write any code, ask me.
	{re: waitRe(`\bbefore `, waitWork, `[^.]{0,60}?\b(wait|ask me|ask for|confirm with me|check with me|get my|need my|i (?:want|need|have|would like) to (?:confirm|approve|agree|validate|review|say))\b`)},
	// Do not write code until I say yes. No code before my OK.
	{re: waitRe(`\b(do not|don't|dont|never|must not|mustn't|should not|shouldn't|may not|no|not|nothing)\b (?:[a-z']+ ){0,2}?`, waitWork, `[^.]{0,60}?\b(?:until|till|before|unless|without)\b (?:you (?:have|get|got) )?(?:my `, waitYes, `|i\b ?`, waitSay, `)`)},
	{re: waitRe(`\b(do not|don't|dont|never|must not|mustn't|should not|shouldn't)\b (?:[a-z']+ ){0,2}?(?:start|begin|proceed|continue|go (?:on|further|ahead)) (?:until|till|before|unless|without) (?:you (?:have|get|got) )?(?:my `, waitYes, `|i\b ?`, waitSay, `)`)},
	{re: waitRe(`\b(do not|don't|dont)\b (?:[a-z']+ ){0,1}?`, waitWork, `[^.]{0,30}?\b(?:yet|for now|right now|at this point|in this (?:turn|step|answer))\b`)},
	// Start coding only once I agree.
	{re: waitRe(`\b(only|start|begin)\b[^.]{0,40}?\b(?:after|once|when|as soon as) (?:my `, waitYes, `|you (?:have|get) my `, waitYes, `|i\b ?`, waitSay, `)`)},

	{re: waitRe(`\b(attends|attendez|attendre) (?:(?:bien|toujours|d'abord|donc|alors|ensuite|la|ici) )*(?:(?:ma|mon|mes) `, waitOui, `|que `, waitJe, `)`), alone: true},
	{re: waitRe(`\b(attends|attendez|attendre|demande|demandez|demander)\b[^.]{0,60}?\bavant (?:de |d'|que tu |tout )?(?:commencer a |te mettre a )?`, waitCode)},
	{re: waitRe(`\bavant (?:de |d'|que tu |tout )?(?:commencer a |te mettre a )?`, waitCode, `[^.]{0,60}?\b(attends|attendez|attendre|demande|demandez|je (?:veux|dois|voudrais) (?:valider|confirmer|approuver|relire)|(?:ma|mon) (?:validation|confirmation|accord|feu vert|approbation))\b`)},
	{re: waitRe(`(\bne |\bn')(?:me |m')?(?:code|codez|ecri\w*|commence\w*|implemente\w*|developpe\w*|construi\w*|(?:touche|modifie|change|cree|genere|fais|faites|ajoute)\w* (?:pas |a |aucun |de |d'|du |encore |le |les )*(?:code|fichiers?|changements?|modifications?|rien|quoi))\b[^.]{0,60}?(?:\b(?:avant|tant que|jusqu'a ce que|sans)\b[^.]{0,20}?`, waitDire, `|\bpas encore\b|\bpour l'instant\b|\bpour le moment\b)`)},
	{re: waitRe(`\b(pas de|pas une ligne de|aucune ligne de|aucun|rien)\b ?(?:code|fichier|modification|changement|implementation)?\b[^.]{0,40}?\b(?:avant|sans|tant que)\b[^.]{0,20}?`, waitDire)},
	{re: waitRe(`\b(seulement|uniquement|commence|commencez)\b[^.]{0,30}?\b(?:apres|une fois|quand|lorsque|des)\b[^.]{0,12}?`, waitDire)},
}

var (
	// waitNot in front of the word turns the sentence around.
	waitNot = regexp.MustCompile(`(?:\bno need(?: for you)? to|\bnot(?: (?:have|need) to)?|n't(?: (?:have|need) to)?|\bdont(?: (?:have|need) to)?|\bnever|\bwithout|\bn'|\bne|\bsans|\bpas besoin (?:de|d')|\binutile (?:de|d')) *$`)
	// waitActor says who has to do something: "the app must", "la page doit".
	waitActor = regexp.MustCompile(`\b([a-z]+) (?:should|must|shall|has to|have to|needs to|need to|will|would|can|doit|doivent|devra|devrait|va|vont|peut)\b`)
	waitIf    = regexp.MustCompile(`^\W*(?:if|si|in case|unless) `)
	waitPart  = regexp.MustCompile(`^\W*(?:before|avant)\b`)
	waitAll   = waitRe(`^\W*(?:before `, waitWork, `|avant (?:de |d'|que tu |tout )?(?:commencer a |te mettre a )?`, waitCode, `)`)
	waitQuote = regexp.MustCompile(`(?m)^\s*>.*$`)
	waitWrap  = regexp.MustCompile(`([a-z,]) *\n *([a-z(])`)
	waitSplit = regexp.MustCompile(`[.!?;]+(?:\s|$)|\n+`)
)

// waitWe are the actors that mean the model itself.
var waitWe = map[string]bool{"you": true, "we": true, "i": true, "then": true, "and": true, "also": true, "konsolai": true, "tu": true, "on": true, "vous": true, "faut": true}

// AsksToWait reports a message that wants the user's yes before any code is
// written: "Then wait for my confirmation before writing code". It is about the
// message itself, so code, quotes and what the app has to do do not count. The
// lists are English and French; the rules of the turn say the same to the model
// for every other wording.
func AsksToWait(message string) bool {
	s := reFence.ReplaceAllString(message, " ")
	s = reInline.ReplaceAllString(s, " ")
	s = waitQuote.ReplaceAllString(s, " ")
	s = reDQuoted.ReplaceAllString(s, " ")
	s = fold(strings.NewReplacer("’", "'", "‘", "'", "*", "", "_", " ", "\t", " ", "\r", "", " - ", ", ").Replace(s))
	s = waitWrap.ReplaceAllString(waitWrap.ReplaceAllString(s, "$1 $2"), "$1 $2")
	for _, sentence := range waitSplit.Split(s, -1) {
		if sentence = strings.Join(strings.Fields(sentence), " "); sentence != "" && sentenceAsksToWait(sentence) {
			return true
		}
	}
	return false
}

func sentenceAsksToWait(s string) bool {
	for _, rule := range waitRules {
		for _, at := range rule.re.FindAllStringSubmatchIndex(s, -1) {
			before := s[:at[2]]
			if waitNot.MatchString(before) {
				continue
			}
			actors := waitActor.FindAllStringSubmatchIndex(before, -1)
			if n := len(actors); n > 0 && !rule.alone && strings.TrimSpace(before[actors[n-1][1]:]) != "" {
				actors = nil // the app is in another part of the sentence
			}
			if rule.alone && waitPart.MatchString(s[at[1]:]) && !waitAll.MatchString(s[at[1]:]) {
				continue // before starting the server, before deleting a file
			}
			theirs := false
			for _, a := range actors {
				theirs = theirs || !waitWe[before[a[2]:a[3]]]
			}
			if theirs || rule.alone && waitIf.MatchString(s) {
				continue
			}
			return true
		}
	}
	return false
}

var (
	// yesStart begins a message that agrees, in the form of fold.
	yesStart = regexp.MustCompile(`^\W*(?:yes|yeah|yep|yup|sure|ok|okay|k|go|go ahead|confirmed?|i confirm|approved?|i approve|agreed?|i agree|lgtm|looks? (?:good|great|fine|perfect)|sounds? (?:good|great)|perfect|great|fine|good|correct|exactly|start|begin|proceed|continue|build it|do it|make it|ship it|let's go|please (?:start|go|proceed|build|do it|continue)|you can (?:start|go|begin|proceed|build|code)|` +
		`oui|ouais|ok|d'accord|vas[- ]y|allez[- ]y|allez|go|je (?:confirme|valide|suis d'accord)|valide|confirme|parfait|c'est (?:bon|parfait|valide|ok)|tres bien|super|commence|lance[- ]toi|tu peux (?:commencer|y aller|coder|lancer))\b`)
	yesNot = regexp.MustCompile(`\b(?:do not|don't|dont|not yet|no|wait|stop|hold on|cancel|instead of building|ne|n'|pas|attends|attendez|arrete|annule)\b`)
)

// IsYes reports a message that agrees with what was proposed before. It can add
// something, "yes, but with port 4000". A question or a no in it is no yes.
func IsYes(message string) bool {
	s := fold(strings.NewReplacer("’", "'", "‘", "'").Replace(strings.TrimSpace(message)))
	return yesStart.MatchString(s) && !strings.Contains(s, "?") && !yesNot.MatchString(s) && !AsksToWait(message)
}
