package writeapi

import (
	"net/http"
	"regexp"
)

// The table of forms (M2-15): every write a person can make from a page, by name. Paths use {name}
// placeholders filled from Path fields; fields with a JSON key make up the request body.

// Input kinds.
const (
	kindHidden   = "hidden"
	kindText     = "text"
	kindTextarea = "textarea"
	kindNumber   = "number"
	kindSelect   = "select"
	// kindChecks is a set of check boxes sent as one list (Multi): a form value is its choices joined by commas.
	kindChecks = "checks"
)

// Limits, as in api/openapi.yaml.
const (
	lenComment     = 4000
	lenTitle       = 200
	lenReplacement = 8000
	lenReason      = 1000
	lenShort       = 500
	lenName        = 40
	lenTarget      = 80
)

// Field names and labels used more than once.
const (
	nameID     = "id"
	nameBody   = "body"
	nameReason = "reason"
	nameRule   = "rule"
	nameTarget = "target"
	nameCursor = "cursor"
	// nameBaseRevision is the revision a revise form was started from.
	nameBaseRevision = "base_revision"
	// nameReasons and nameRiders are the check-box fields of the Oppose form.
	nameReasons  = "reasons"
	opBillOppose = "bill-oppose"
	nameRiders   = "riders"
	labelRule    = "Rule id"
	labelWhy     = "Reason"
	labelItem    = "Item (comment/<id>, thread/<id>, suggestion/<id>, steward-note/<id>)"
	valSupport   = "support"
	keyValue     = "value"
)

// pathValuePattern limits what may fill a {placeholder} of an operation's API path.
var pathValuePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_:.-]{0,191}$`)

// field is one input of a form.
type field struct {
	Name     string
	Label    string
	Kind     string
	JSON     string // dotted key in the request body; empty when the field is not in the body
	Path     bool   // fills the {Name} placeholder of the API path
	Required bool
	Keep     bool // an empty value is sent (a markup reason is cleared this way)
	Multi    bool // the body holds a list: the comma-joined choices of a kindChecks field
	Int      bool
	Limit    int
	Options  []string
}

// op is one write a person can make from a form.
type op struct {
	Name    string
	Title   string
	Intro   string
	Method  string
	Path    string
	Button  string
	Fixed   map[string]any
	Fields  []field
	Content bool   // the public-content warning shows above the form
	Created string // thread or suggestion: the answer's id names the page to land on
}

// createdSubscription marks a form whose answer id is a push subscription, not a page.
const createdSubscription = "subscription"

func withCreated(created string, o op) op {
	o.Created = created
	return o
}

func idField() field { return field{Name: nameID, Kind: kindHidden, Path: true, Required: true} }

func hidden(name, key string, required bool) field {
	return field{Name: name, Kind: kindHidden, JSON: key, Required: required}
}

func textField(name, label string, limit int, required bool) field {
	return field{Name: name, Label: label, Kind: kindText, JSON: name, Limit: limit, Required: required}
}

func areaField(name, label string, limit int, required bool) field {
	return field{Name: name, Label: label, Kind: kindTextarea, JSON: name, Limit: limit, Required: required}
}

func lineFields() []field {
	return []field{
		hidden("bill", "anchor.bill", true), hidden("code", "anchor.code", true), hidden("section", "anchor.section", true),
		{Name: "from", Label: "First line", Kind: kindNumber, JSON: "anchor.from", Int: true, Required: true},
		{Name: "to", Label: "Last line", Kind: kindNumber, JSON: "anchor.to", Int: true, Required: true},
	}
}

func simple(name, title, intro, method, path, button string, fixed map[string]any, f ...field) op {
	return op{Name: name, Title: title, Intro: intro, Method: method, Path: path, Button: button, Fixed: fixed, Fields: f}
}

// lookupOp returns the form of that name.
func lookupOp(name string) (op, bool) {
	for _, group := range [][]op{writingOps(), signalOps(), moderationOps(), accountOps()} {
		for _, o := range group {
			if o.Name == name {
				return o, true
			}
		}
	}
	return op{}, false
}

func writingOps() []op {
	return []op{
		{
			Name: "comment", Title: "Comment on these lines", Method: http.MethodPost, Path: "/v1/threads",
			Button: "Publish comment", Content: true, Created: "thread",
			Fields: append(lineFields(), areaField(nameBody, "Your comment", lenComment, true)),
		},
		{
			Name: "reply", Title: "Reply to a thread", Method: http.MethodPost, Path: "/v1/threads/{id}/comments",
			Button: "Publish reply", Content: true,
			Fields: []field{idField(), areaField(nameBody, "Your reply", lenComment, true)},
		},
		{
			Name: "suggestion-comment", Title: "Comment on this suggested edit", Method: http.MethodPost,
			Path:   "/v1/suggestions/{id}/comments",
			Button: "Publish comment", Content: true,
			Fields: []field{idField(), areaField(nameBody, "Your comment", lenComment, true)},
		},
		{
			Name: "suggest", Title: "Suggest an edit", Method: http.MethodPost, Path: "/v1/suggestions",
			Intro: "Write the words you would put in place of these lines. " +
				"Leave the replacement empty to suggest deleting them. " +
				"{limit}",
			Button: "Publish suggested edit", Content: true, Created: "suggestion",
			Fields: append(lineFields(),
				textField("title", "Short title", lenTitle, true),
				areaField("replacement", "Replacement words", lenReplacement, false),
				areaField(nameReason, "Why", lenReason, true)),
		},
		{
			Name: "revise", Title: "Revise your suggested edit", Method: http.MethodPost, Path: "/v1/suggestions/{id}/revisions",
			Intro: "You may revise at any time. After people have supported or commented on it, " +
				"the suggested edit is shown as edited and they are told.",
			Button: "Publish revision", Content: true,
			Fields: []field{
				idField(),
				{Name: nameBaseRevision, Kind: kindHidden, JSON: nameBaseRevision, Int: true, Required: true},
				textField("title", "Short title", lenTitle, true),
				areaField("replacement", "Replacement words", lenReplacement, false),
				areaField(nameReason, "Why", lenReason, true),
			},
		},
		simple("withdraw-suggestion", "Withdraw your suggested edit",
			"Its address stays; its text is no longer shown. Support for it ends.",
			http.MethodDelete, "/v1/suggestions/{id}", "Withdraw suggested edit", nil, idField()),
		simple("withdraw-comment", "Withdraw your comment", "Its address stays; its text is no longer shown.",
			http.MethodDelete, "/v1/comments/{id}", "Withdraw comment", nil, idField()),
		simple("wording-fix", "Decide on the offered wording fix",
			"A steward offered new wording. Accepting publishes it as a new revision of your suggested edit.",
			http.MethodPost, "/v1/suggestions/{id}/wording-fix", "Decide", nil, idField(),
			field{
				Name: "decision", Label: "Decision", Kind: kindSelect, JSON: "decision", Required: true,
				Options: []string{"accept", "reject"},
			}),
		simple("flag", "Flag this for moderators",
			"Name the published rule you think it breaks. Moderators review flags; you are never named.",
			http.MethodPost, "/v1/flags", "Send flag", nil,
			hidden(nameTarget, nameTarget, true), ruleSelect()),
	}
}

func signalOps() []op {
	const private = "Your signal is private. Published counts change only when a batch is published."
	const billSignal = "/v1/signals/bill_signal/{id}"
	return []op{
		simple(valSupport, "Support this suggested edit", private,
			http.MethodPut, "/v1/signals/support/{id}", "Support", map[string]any{keyValue: valSupport}, idField()),
		simple("unsupport", "Withdraw your support", "",
			http.MethodDelete, "/v1/signals/support/{id}", "Withdraw support", nil, idField()),
		simple("bill-support", "Support this bill", private,
			http.MethodPut, billSignal, "Support the bill", map[string]any{keyValue: valSupport}, idField()),
		simple(opBillOppose, "Oppose this bill",
			private+" Reasons are optional. Rider sections can be chosen only with the reason unrelated riders.",
			http.MethodPut, billSignal, "Oppose the bill", map[string]any{keyValue: "oppose"}, idField(),
			field{Name: nameReasons, Label: "Why you oppose it (optional)", Kind: kindChecks, JSON: "reasons", Multi: true},
			field{
				Name: nameRiders, Label: "Sections that are riders (from the latest version)", Kind: kindChecks,
				JSON: "rider_sections", Multi: true,
			}),
		simple("bill-withdraw", "Withdraw your signal on this bill", "",
			http.MethodDelete, billSignal, "Withdraw signal", nil, idField()),
		simple("markup-request", "Ask for this bill to be marked up",
			"The reason is optional and private; it is never published.",
			http.MethodPut, "/v1/markup-requests/{id}", "Request markup", nil, idField(),
			field{
				Name: nameReason, Label: "Reason (optional)", Kind: kindTextarea, JSON: nameReason,
				Keep: true, Limit: lenReason,
			}),
		simple("markup-withdraw", "Withdraw your markup request", "",
			http.MethodDelete, "/v1/markup-requests/{id}", "Withdraw request", nil, idField()),
	}
}

func moderationOps() []op {
	item := func() field { return textField(nameTarget, labelItem, lenTarget, true) }
	return []op{
		simple("steward", "Steward action",
			"For stewards. Each action is written to the public log first, with the optional note, under your role id. "+
				"A re-anchor may cover any number of lines, but a long one reads poorly on a phone.",
			http.MethodPost, "/v1/steward/suggestions/{id}/actions", "Apply action", nil, idField(),
			field{
				Name: testIDAction, Label: "Action", Kind: kindSelect, JSON: testIDAction, Required: true,
				Options: []string{"mark-well-formed", "offer-wording-fix", "re-anchor", "flag-changed"},
			},
			field{
				Name: "note", Label: "Public note (optional, shown with the action under your role id)", Kind: kindTextarea,
				JSON: "note", Limit: lenShort,
			},
			field{
				Name: "fix_title", Label: "Wording fix: title (offer-wording-fix)", Kind: kindText,
				JSON: "wording_fix.title", Limit: lenTitle,
			},
			field{
				Name: "fix_replacement", Label: "Wording fix: replacement", Kind: kindTextarea,
				JSON: "wording_fix.replacement", Limit: lenReplacement,
			},
			field{
				Name: "fix_reason", Label: "Wording fix: reason", Kind: kindTextarea,
				JSON: "wording_fix.reason", Limit: lenReason,
			},
			field{Name: "bill", Label: "Re-anchor: bill id", Kind: kindText, JSON: "anchor.bill"},
			field{Name: "code", Label: "Re-anchor: version code", Kind: kindText, JSON: "anchor.code"},
			field{Name: "section", Label: "Re-anchor: section", Kind: kindText, JSON: "anchor.section"},
			field{Name: "from", Label: "Re-anchor: first line", Kind: kindNumber, JSON: "anchor.from", Int: true},
			field{Name: "to", Label: "Re-anchor: last line", Kind: kindNumber, JSON: "anchor.to", Int: true}),
		simple("dismiss-flag", "Dismiss a flag", "For moderators. The log entry names the rule, never the words.",
			http.MethodPost, "/v1/moderator/flags/{id}/dismissal", "Dismiss flag", nil, idField(),
			textField(nameReason, labelWhy, lenShort, false)),
		simple("remove", "Remove an item", "For moderators. The log entry names the rule, never the words.",
			http.MethodPost, "/v1/moderator/removals", "Remove item", nil, item(),
			ruleSelect(), textField(nameReason, labelWhy, lenShort, false),
			hidden("flag_id", "flag_id", false)),
		simple("undo", "Undo one of your own actions",
			"A removed comment can be restored within 24 hours, a removed suggested edit within 7 days, and a "+
				"suspension lifted within 6 months. The reason is written to the public log like the action.",
			http.MethodPost, "/v1/moderator/actions/{id}/undo", "Undo", nil, idField(),
			textField(nameReason, labelWhy, lenShort, true)),
		simple("suspend", "Suspend an author", "For moderators. The author is found from the item and is never shown.",
			http.MethodPost, "/v1/moderator/suspensions", "Suspend author", nil, item(),
			ruleSelect(), textField(nameReason, labelWhy, lenShort, true)),
	}
}

func accountOps() []op {
	return []op{
		simple("mark-read", "Mark the inbox as read", "", http.MethodPost, "/v1/me/notifications/read",
			"Mark as read", nil, hidden(nameCursor, nameCursor, true)),
		simple("name", "Choose your display name", "Private to you. Pages show a per-bill pseudonym, never this name.",
			http.MethodPut, "/v1/me", "Save name", nil, textField("display_name", "Display name", lenName, true)),
		simple("signout", "Sign out", "", http.MethodPost, "/auth/signout", "Sign out", nil),
		// The no-script path: the page subscribes this device
		// in the browser and hands the subscription to this form; the answer carries the subscription id.
		withCreated(createdSubscription, simple("push-subscribe", "Turn on device notifications",
			"This device will get a notice that there is something new in your inbox. It never shows what.",
			http.MethodPut, "/v1/me/push-subscriptions", "Turn on for this device", nil,
			hidden("endpoint", "endpoint", true), hidden("p256dh", "keys.p256dh", true), hidden("auth", "keys.auth", true))),
		simple("push-unsubscribe", "Turn off device notifications", "",
			http.MethodDelete, "/v1/me/push-subscriptions/{id}", "Turn off for this device", nil, idField()),
	}
}
