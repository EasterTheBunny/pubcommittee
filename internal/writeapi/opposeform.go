package writeapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/easterthebunny/pubcommittee/internal/data"
	"github.com/easterthebunny/pubcommittee/internal/review"
)

// reasonLabel is the words of a reason tag on the Oppose form.
func reasonLabel(tag string) string {
	switch tag {
	case data.ReasonTooComplex:
		return "Too complex"
	case data.ReasonUnrelatedRiders:
		return "Unrelated riders"
	case data.ReasonDisagreeWithPolicy:
		return "I disagree with the policy"
	}
	return tag
}

// choicesOf returns the check boxes of a kindChecks field: the reason tags, or the sections of the bill's latest
// version, each checked when the form value holds it. A field of another kind has none.
func (s *Server) choicesOf(r *http.Request, o op, f field, vals map[string]string) []choice {
	if f.Kind != kindChecks || o.Name != opBillOppose {
		return nil
	}
	on := splitChoices(vals[f.Name])
	if f.Name == nameReasons {
		out := make([]choice, 0, len(data.ReasonTags()))
		for _, tag := range data.ReasonTags() {
			out = append(out, choice{Value: tag, Label: reasonLabel(tag), On: slices.Contains(on, tag)})
		}
		return out
	}
	return s.riderChoices(r, vals[nameID], on)
}

// riderChoices lists the sections of the latest version of the bill as check boxes.
func (s *Server) riderChoices(r *http.Request, billID string, on []string) []choice {
	bill, ok := parseBill(billID)
	if !ok || s.review.Text == nil {
		return nil
	}
	ver, err := s.latestVersion(r.Context(), bill)
	if err != nil {
		return nil
	}
	out := make([]choice, 0, len(ver.Sections))
	for _, sec := range ver.Sections {
		id := review.SectionID(sec.Path)
		label := strings.TrimSpace(sec.Label + " " + sec.Heading)
		if label == "" {
			label = "Section " + id
		}
		out = append(out, choice{Value: id, Label: label, On: slices.Contains(on, id)})
	}
	return out
}

// ownOpposeChoices fills vals with the reasons and rider sections the person already holds on the bill, so
// choosing Oppose again starts from them. A person who has none, or whose list cannot be read, starts empty.
func (s *Server) ownOpposeChoices(r *http.Request, vals map[string]string) {
	bill, ok := parseBill(vals[nameID])
	if !ok {
		return
	}
	var page struct {
		Items []signalEntry `json:"items"`
	}
	status, _, out := s.dispatch(r, http.MethodGet, "/v1/me/signals", nil, "")
	if status != http.StatusOK || json.Unmarshal(out, &page) != nil {
		return
	}
	id := review.BillID(bill) + ":"
	var reasons, riders []string
	for _, e := range page.Items {
		rest, ok := strings.CutPrefix(e.Item.ID, id)
		if !ok {
			continue
		}
		switch e.Item.Kind {
		case string(data.ItemOpposeReason):
			reasons = append(reasons, rest)
		case string(data.ItemRiderTag):
			riders = append(riders, rest)
		}
	}
	vals[nameReasons], vals[nameRiders] = strings.Join(reasons, ","), strings.Join(riders, ",")
}
