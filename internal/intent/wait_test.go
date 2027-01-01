package intent

import "testing"

func TestAsksToWait(t *testing.T) {
	for _, s := range []string{
		"Then wait for my confirmation before writing code",
		"Build a members app for our chess club. First list the open questions and propose the structure. Then wait for my confirmation before writing code.",
		"The app must have login, logout and a members page, show me the plan and wait for my confirmation before you write any code.",
		"Show me the design and wait for my OK.",
		"Propose an architecture, then stop and wait for my approval.",
		"Explain your plan. Wait until I approve it.",
		"Please wait for me to confirm.",
		"I want you to wait for my go-ahead before coding.",
		"You must wait for my explicit approval before making any changes.",
		"Wait for confirmation before implementing anything.",
		"Step 1: the plan. Step 2: wait for my\nconfirmation. Step 3: the code.",
		"Do not write any code until I confirm.",
		"Don’t write code before I say yes.",
		"don't start coding until you have my approval",
		"Do not start until I say so",
		"Never change any file before I agree.",
		"No code before my OK!",
		"Do not write any code yet, only tell me how you would do it.",
		"Don't change anything for now.",
		"Before writing any code, ask me for confirmation.",
		"Before you start coding, I want to approve the plan.",
		"Ask me before you change any files.",
		"Get my approval before you start the implementation.",
		"Start coding only once I have confirmed.",
		"Only write the code after my approval.",
		"- list the pages\n- **wait for my confirmation before writing code**\n- use Node only",
		"Propose-moi un plan puis attends ma confirmation avant de coder.",
		"Fais le design et attends mon accord.",
		"Attendez ma validation avant d’écrire du code.",
		"Il faut attendre que je valide.",
		"N'écris pas de code avant ma validation.",
		"ne commence pas tant que je n'ai pas validé",
		"Ne modifie aucun fichier sans mon accord.",
		"Pas de code avant mon feu vert.",
		"Avant de coder, demande-moi confirmation.",
		"Demande-moi avant de modifier quoi que ce soit.",
		"Ne code pas encore.",
		"Commence seulement quand je te donne mon accord.",
	} {
		if !AsksToWait(s) {
			t.Errorf("not seen: %q", s)
		}
	}
	for _, s := range []string{
		"",
		"Build a members app for our chess club. Node only, no packages. Write tests and run them.",
		"The app should wait for my confirmation before it deletes a file.",
		"The bot must send a message and wait for my approval.",
		"Add a dialog: the page waits for confirmation before deleting a member.",
		"The server has to wait for my confirmation before writing the file to disk.",
		"After signup the user must confirm the email before they can log in.",
		"New members cannot write posts until an admin approves them.",
		"Users can not change the file before the owner accepts.",
		"Do not wait for my confirmation, just build it.",
		"Don't ask me before writing code.",
		"There is no need to wait for my confirmation before writing code.",
		"Write the code without waiting for my approval.",
		"If you need a package, wait for my confirmation.",
		"Wait for my confirmation before starting the server.",
		"Do not start the server until I tell you.",
		"Do not touch the database before I confirm.",
		"Attends ma confirmation avant de supprimer les anciens fichiers.",
		"The CLI should ask me before it changes files.",
		"Add a test that waits for the server before it starts.",
		"The login waits 10 minutes after 5 wrong passwords.",
		"The page must build the invoice once I approve the order.",
		"Do not change the README. Do not commit before I say so.",
		"Fix the text \"wait for my confirmation before writing code\" on the start page.",
		"Rename `waitForMyConfirmation` and run the tests before writing the changelog.",
		"> wait for my confirmation before writing code\nWhat does this line mean for the bot?",
		"```\nwait for my confirmation before writing code\n```\nTranslate this into French in locales/fr.json.",
		"No packages, no frameworks. Check the input before you save it.",
		"Check that the file exists before writing it.",
		"Ajoute une page de connexion et écris les tests.",
		"L'application doit attendre ma confirmation avant de supprimer un fichier.",
		"N'attends pas ma confirmation, fais-le.",
		"Fais-le sans attendre mon accord.",
		"Ne lance pas le serveur avant ma confirmation.",
		"Le script attend ma réponse avant d'envoyer le mail.",
	} {
		if AsksToWait(s) {
			t.Errorf("seen in %q", s)
		}
	}
}

func TestIsYes(t *testing.T) {
	for _, s := range []string{"yes", "Yes, go", "ok", "OK!", "go ahead", "I confirm", "Confirmed, but use port 4000", "Looks good, start", "perfect", "build it",
		"you can start coding", "oui", "Oui, vas-y", "d’accord", "Je valide", "c'est bon", "Parfait, commence"} {
		if !IsYes(s) {
			t.Errorf("no yes: %q", s)
		}
	}
	for _, s := range []string{"", "no", "yes?", "ok, but why scrypt?", "Use SQLite instead", "not yet", "wait", "ok wait for my confirmation again before writing code", "Yes, but do not start yet",
		"non", "pas encore", "what does the plan cost", "google login too"} {
		if IsYes(s) {
			t.Errorf("a yes: %q", s)
		}
	}
}
