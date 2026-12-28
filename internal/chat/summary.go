package chat

// Summary describes one conversation of a radio for a conversation list.
type Summary struct {
	Conversation string `json:"conversation"`
	Unread       int    `json:"unread"`
	Queued       int    `json:"queued"`
	Last         Record `json:"last"`
}

// Hidden counts the records of a radio that a target filter leaves out.
type Hidden struct {
	Messages int `json:"messages"`
	Unread   int `json:"unread"`
}

// Summaries lists the conversations of a radio, the one with the newest record
// first. With a target, only records of that target are summarised and the
// others are counted, so that a caller can say that there is more.
func (s *Store) Summaries(radio string, t *Target) ([]Summary, Hidden) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out, hidden := []Summary{}, Hidden{}
	at := map[string]int{}
	for i := len(s.state.Records) - 1; i >= 0; i-- {
		r := s.state.Records[i]
		if r.Radio != radio {
			continue
		}
		if t != nil && r.Target != *t {
			hidden.Messages++
			if r.Unread {
				hidden.Unread++
			}
			continue
		}
		j, ok := at[r.Conversation]
		if !ok {
			j = len(out)
			at[r.Conversation] = j
			out = append(out, Summary{Conversation: r.Conversation, Last: r})
		}
		if r.Unread {
			out[j].Unread++
		}
		if r.Status == "queued" {
			out[j].Queued++
		}
	}
	return out, hidden
}
