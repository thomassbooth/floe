package cli

import "github.com/thomassbooth/floe/internal/domain"

type questionJSON struct {
	ID    string             `json:"id"`
	Kind  string             `json:"kind"`
	Items []questionItemJSON `json:"items"`
}

type questionItemJSON struct {
	Header   string               `json:"header,omitempty"`
	Text     string               `json:"text"`
	Dir      string               `json:"dir,omitempty"`
	Multi    bool                 `json:"multi"`
	FreeText bool                 `json:"free_text"`
	Options  []questionOptionJSON `json:"options"`
}

type questionOptionJSON struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	InWindow    bool   `json:"in_window,omitempty"`
}

func toQuestionJSON(q *domain.Question) *questionJSON {
	if q == nil {
		return nil
	}
	out := &questionJSON{ID: q.ID, Kind: string(q.Kind)}
	for _, it := range q.Items {
		item := questionItemJSON{Header: it.Header, Text: it.Text, Dir: it.Dir, Multi: it.Multi, FreeText: it.FreeText}
		for _, o := range it.Options {
			item.Options = append(item.Options, questionOptionJSON(o))
		}
		out.Items = append(out.Items, item)
	}
	return out
}
