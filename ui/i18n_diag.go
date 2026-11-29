package ui

// The words of the Diagnostics tab. Same rules as i18n.go: a locale has every
// key and the same fmt verbs. "not measured" is always said in words, never
// replaced by a number.
var enDiag = map[string]string{
	"tab.diagnostics":     "Diagnostics",
	"diag.notmeasured":    "not measured",
	"diag.notmeasuredwhy": "not measured: %s",
	"diag.partialwhy":     "partly measured: %s",

	"diag.budget":   "GitHub REST budget",
	"diag.spenders": "Who spent the last hour",
	"bcol.token":    "Token",
	"bcol.resource": "Resource",
	"bcol.left":     "Left",
	"bcol.reset":    "Resets",
	"bcol.read":     "Read",
	"scol.session":  "Session",
	"scol.program":  "Program",
	"scol.calls":    "Calls",
	"scol.units":    "Units",

	"bd.reading":      "reading the call ledger...",
	"bd.ok":           "read from the call ledger and GitHub's free rate-limit endpoint; no token is shown",
	"bd.left":         "%d / %d (%d %%)",
	"bd.read":         "%s, %s",
	"bd.resetin":      "%s (in %d min)",
	"bd.resetpast":    "%s (past)",
	"bd.secondary":    ", secondary limit %s",
	"bd.nosession":    "no session",
	"bd.unattributed": "unattributed",
}

var frDiag = map[string]string{
	"tab.diagnostics":     "Diagnostics",
	"diag.notmeasured":    "non mesuré",
	"diag.notmeasuredwhy": "non mesuré : %s",
	"diag.partialwhy":     "mesure partielle : %s",

	"diag.budget":   "Budget REST de GitHub",
	"diag.spenders": "Qui a dépensé la dernière heure",
	"bcol.token":    "Jeton",
	"bcol.resource": "Ressource",
	"bcol.left":     "Reste",
	"bcol.reset":    "Remise à zéro",
	"bcol.read":     "Lu",
	"scol.session":  "Session",
	"scol.program":  "Programme",
	"scol.calls":    "Appels",
	"scol.units":    "Unités",

	"bd.reading":      "lecture du journal des appels...",
	"bd.ok":           "lu dans le journal des appels et le point gratuit rate-limit de GitHub ; aucun jeton n'est affiché",
	"bd.left":         "%d / %d (%d %%)",
	"bd.read":         "%s, %s",
	"bd.resetin":      "%s (dans %d min)",
	"bd.resetpast":    "%s (passée)",
	"bd.secondary":    ", limite secondaire %s",
	"bd.nosession":    "hors session",
	"bd.unattributed": "non attribué",
}
