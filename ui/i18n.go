package ui

import (
	"fmt"

	"github.com/go-widgets/toolkit"
)

// The words of the interface, by key. English is the fallback of every locale: a
// key a table lacks shows its English text, and the i18ntest check in the tests
// refuses a catalog in which a locale lacks a key or changes a %-verb.
var enMsgs = map[string]string{
	"tab.graph":      "Graph",
	"tab.quota":      "Quota",
	"tab.guardrails": "Guardrails",

	"hdr.expired":    "expired leases",
	"hdr.sessions":   "Sessions (t)",
	"hdr.theme":      "Theme",
	"hdr.language":   "Language",
	"theme.system":   "Theme: System",
	"theme.light":    "Theme: Light",
	"theme.dark":     "Theme: Dark",
	"lang.auto":      "Language: Auto",
	"lang.name.en":   "English",
	"lang.name.fr":   "Français",
	"status.waiting": "waiting for the collector...",

	"row.active": "ACTIVE",
	"row.idle":   "idle",
	"row.notr":   "no tr.",

	"conn.connecting":  "connecting",
	"conn.connected":   "connected",
	"conn.dial":        "cannot dial",
	"conn.lost":        "lost",
	"conn.ended":       "stream ended",
	"err.notconnected": "not connected to the server",

	"dec.all":       "All decisions",
	"gcol.lesson":   "Lesson",
	"gcol.recur":    "Recur.",
	"gcol.last":     "Last",
	"gcol.decision": "Decision",
	"gcol.gate":     "Gate",
	"gcol.after":    "After gate",
	"gcol.flag":     "Flag",

	"lbl.account":  "account",
	"lbl.span":     "span",
	"lbl.decision": "decision",

	"cap.na":         "n/a",
	"cap.stale":      "stale",
	"cap.notcounted": "not counted",
	"cap.yes":        "active",

	"acct.unknownrec": "unknown account (recorded before accounts were told apart)",
	"acct.unknown":    "unknown account",
	"acct.account":    "account",
	"acct.activemark": " - active",

	"panel.title":    "Sessions and details",
	"card.sessions":  "Sessions",
	"card.details":   "Details",
	"filter.clear":   "Clear filters",
	"state.all":      "All states",
	"state.active":   "Active",
	"state.idle":     "Idle",
	"last.any":       "Any activity",
	"last.10m":       "< 10 min",
	"last.1h":        "< 1 h",
	"last.6h":        "< 6 h",
	"last.24h":       "< 24 h",
	"repo.all":       "All repositories",
	"ctx.of":         "Context of",
	"ctx.context":    "Context",
	"col.state":      "State",
	"col.session":    "Session",
	"col.context":    "Context",
	"col.model":      "Model",
	"col.repository": "Repository",
	"col.task":       "Task",
	"col.last":       "Last",
	"col.agents":     "Agents",

	"btn.ok":     "OK",
	"btn.cancel": "Cancel",
	"btn.reset":  "Reset",
	"btn.rename": "Rename...",
	"btn.colour": "Colour...",

	"rename.title":       "Rename account",
	"rename.body":        "Display name (empty removes it)",
	"rename.placeholder": "display name, e.g. Labo (team)",
	"rename.unsupported": "this view cannot rename accounts",
	"colour.title":       "Colour of account",
	"colour.body":        "Colour of the account's lines (Reset: automatic)",
	"colour.unsupported": "this view cannot colour accounts",

	"span.5h":      "5 h",
	"span.7d":      "7 days",
	"span.4x7d":    "4 x 7 days",
	"kind.out":     "output",
	"kind.cache":   "cache read",
	"quota.tokens": "tokens (4 x 7 days)",

	"card.output":     "Output tokens",
	"card.cache":      "Cache-read tokens",
	"card.official":   "Official usage (each window, in %)",
	"card.weekly":     "Tokens per week",
	"card.cumulative": "Cumulative tokens by day of the week",
	"card.weekpct":    "Official weekly usage, in % (recorded)",
	"card.accounts":   "Accounts: usage and capacity left",
	"card.officialby": "Official usage by account (each window, in %)",
	"card.perday":     "Tokens per calendar day, all accounts",
	"card.weekpctby":  "Official weekly usage by account, in %, each account's resets marked",
	"all.accounts":    "All (aggregated)",

	"cap.account":   "Account",
	"cap.plan":      "Plan",
	"cap.5h":        "5 h",
	"cap.weekly":    "Weekly",
	"cap.weeksleft": "Weeks left",
	"cap.reset":     "Weekly reset",
	"cap.active":    "Active",

	"guard.recurrences": "Recurrences per week (dashed lines: a gate landed)",
	"guard.refusals":    "Gate refusals per week, by gate",
	"guard.lessons":     "Lessons",
	"guard.selected":    "Selected lesson",
}

var frMsgs = map[string]string{
	"tab.graph":      "Graphe",
	"tab.quota":      "Quota",
	"tab.guardrails": "Garde-fous",

	"hdr.expired":    "baux expirés",
	"hdr.sessions":   "Sessions (t)",
	"hdr.theme":      "Thème",
	"hdr.language":   "Langue",
	"theme.system":   "Thème : Système",
	"theme.light":    "Thème : Clair",
	"theme.dark":     "Thème : Sombre",
	"lang.auto":      "Langue : Auto",
	"lang.name.en":   "English",
	"lang.name.fr":   "Français",
	"status.waiting": "en attente du collecteur...",

	"row.active": "ACTIVE",
	"row.idle":   "inactive",
	"row.notr":   "sans tr.",

	"conn.connecting":  "connexion",
	"conn.connected":   "connecté",
	"conn.dial":        "connexion impossible",
	"conn.lost":        "perdue",
	"conn.ended":       "flux terminé",
	"err.notconnected": "non connecté au serveur",

	"dec.all":       "Toutes les décisions",
	"gcol.lesson":   "Leçon",
	"gcol.recur":    "Récid.",
	"gcol.last":     "Dernière",
	"gcol.decision": "Décision",
	"gcol.gate":     "Porte",
	"gcol.after":    "Après la porte",
	"gcol.flag":     "Drapeau",

	"lbl.account":  "compte",
	"lbl.span":     "durée",
	"lbl.decision": "décision",

	"cap.na":         "n/d",
	"cap.stale":      "périmé",
	"cap.notcounted": "non compté",
	"cap.yes":        "actif",

	"acct.unknownrec": "compte inconnu (enregistré avant que les comptes soient distingués)",
	"acct.unknown":    "compte inconnu",
	"acct.account":    "compte",
	"acct.activemark": " - actif",

	"panel.title":    "Sessions et détails",
	"card.sessions":  "Sessions",
	"card.details":   "Détails",
	"filter.clear":   "Effacer les filtres",
	"state.all":      "Tous les états",
	"state.active":   "Active",
	"state.idle":     "Inactive",
	"last.any":       "Toute activité",
	"last.10m":       "< 10 min",
	"last.1h":        "< 1 h",
	"last.6h":        "< 6 h",
	"last.24h":       "< 24 h",
	"repo.all":       "Tous les dépôts",
	"ctx.of":         "Contexte de",
	"ctx.context":    "Contexte",
	"col.state":      "État",
	"col.session":    "Session",
	"col.context":    "Contexte",
	"col.model":      "Modèle",
	"col.repository": "Dépôt",
	"col.task":       "Tâche",
	"col.last":       "Dernière",
	"col.agents":     "Agents",

	"btn.ok":     "OK",
	"btn.cancel": "Annuler",
	"btn.reset":  "Réinitialiser",
	"btn.rename": "Renommer...",
	"btn.colour": "Couleur...",

	"rename.title":       "Renommer le compte",
	"rename.body":        "Nom affiché (vide : le retire)",
	"rename.placeholder": "nom affiché, p. ex. Labo (équipe)",
	"rename.unsupported": "cette vue ne peut pas renommer les comptes",
	"colour.title":       "Couleur du compte",
	"colour.body":        "Couleur des lignes du compte (Réinitialiser : automatique)",
	"colour.unsupported": "cette vue ne peut pas colorer les comptes",

	"span.5h":      "5 h",
	"span.7d":      "7 jours",
	"span.4x7d":    "4 x 7 jours",
	"kind.out":     "sortie",
	"kind.cache":   "lecture du cache",
	"quota.tokens": "jetons (4 x 7 jours)",

	"card.output":     "Jetons de sortie",
	"card.cache":      "Jetons lus dans le cache",
	"card.official":   "Usage officiel (chaque fenêtre, en %)",
	"card.weekly":     "Jetons par semaine",
	"card.cumulative": "Jetons cumulés par jour de la semaine",
	"card.weekpct":    "Usage hebdomadaire officiel, en % (enregistré)",
	"card.accounts":   "Comptes : usage et capacité restante",
	"card.officialby": "Usage officiel par compte (chaque fenêtre, en %)",
	"card.perday":     "Jetons par jour calendaire, tous comptes",
	"card.weekpctby":  "Usage hebdomadaire officiel par compte, en %, remises à zéro de chaque compte marquées",
	"all.accounts":    "Tous (agrégé)",

	"cap.account":   "Compte",
	"cap.plan":      "Offre",
	"cap.5h":        "5 h",
	"cap.weekly":    "Hebdo",
	"cap.weeksleft": "Semaines restantes",
	"cap.reset":     "Remise à zéro hebdo",
	"cap.active":    "Active",

	"guard.recurrences": "Récidives par semaine (tirets : une porte est posée)",
	"guard.refusals":    "Refus des portes par semaine, par porte",
	"guard.lessons":     "Leçons",
	"guard.selected":    "Leçon choisie",
}

// Catalog is every locale of the interface; English answers for a missing key.
var Catalog = toolkit.NewCatalog("en").Add("en", enAll).Add("fr", frAll)

// enAll and frAll are the chrome's tables and the data texts' (i18n_data.go).
var (
	enAll = merge(merge(merge(enMsgs, enData), enCaps), enDiag)
	frAll = merge(merge(merge(frMsgs, frData), frCaps), frDiag)
)

func merge(a, b map[string]string) map[string]string {
	out := make(map[string]string, len(a)+len(b))
	for _, m := range []map[string]string{a, b} {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// T is the text of key in the language in use. It reads the toolkit's global
// localizer, which the ViewModel points at Catalog whenever the language changes,
// and answers the English text before any language is chosen.
func T(key string) string { return toolkit.Tr(key, enAll[key]) }

// Tf is T with fmt verbs filled in; i18ntest.Check keeps every locale's verbs the
// same as English's, so the arguments fit whichever language is in force.
func Tf(key string, args ...any) string { return fmt.Sprintf(T(key), args...) }
