package acp

import "encoding/json"

// The session/update kinds.
const (
	UpdateUserMessageChunk  = "user_message_chunk"
	UpdateAgentMessageChunk = "agent_message_chunk"
	UpdateAgentThoughtChunk = "agent_thought_chunk"
	UpdateToolCall          = "tool_call"
	UpdateToolCallUpdate    = "tool_call_update"
	UpdatePlan              = "plan"
	UpdateAvailableCommands = "available_commands_update"
	UpdateCurrentMode       = "current_mode_update"
	UpdateConfigOptions     = "config_option_update"
	UpdateSessionInfo       = "session_info_update"
	// UpdateReplayComplete is v2's end-of-replay marker on session/resume.
	UpdateReplayComplete = "replay_complete"
)

// Tool call statuses.
const (
	ToolPending    = "pending"
	ToolInProgress = "in_progress"
	ToolCompleted  = "completed"
	ToolFailed     = "failed"
)

// ToolCallContent is one item of a tool call's content: {"type":"content",
// "content": <ContentBlock>} or another kind (diff, terminal) kept in Raw.
type ToolCallContent struct {
	Type    string
	Content *ContentBlock
	Raw     json.RawMessage
}

// MarshalJSON implements json.Marshaler.
func (c ToolCallContent) MarshalJSON() ([]byte, error) {
	if len(c.Raw) > 0 {
		return c.Raw, nil
	}
	return json.Marshal(struct {
		Type    string        `json:"type"`
		Content *ContentBlock `json:"content,omitempty"`
	}{c.Type, c.Content})
}

// UnmarshalJSON implements json.Unmarshaler.
func (c *ToolCallContent) UnmarshalJSON(b []byte) error {
	var w struct {
		Type    string        `json:"type"`
		Content *ContentBlock `json:"content"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	*c = ToolCallContent{Type: w.Type, Content: w.Content}
	if w.Type != "content" {
		c.Raw = append(json.RawMessage(nil), b...)
	}
	return nil
}

// ToolCallUpdate is the fields of a tool call. In a tool_call update it is the
// whole call; in a tool_call_update and in a permission request only
// ToolCallID is required and the rest change what they set.
type ToolCallUpdate struct {
	ToolCallID string            `json:"toolCallId"`
	Title      string            `json:"title,omitempty"`
	Kind       string            `json:"kind,omitempty"`
	Status     string            `json:"status,omitempty"`
	Content    []ToolCallContent `json:"content,omitempty"`
	RawInput   json.RawMessage   `json:"rawInput,omitempty"`
	RawOutput  json.RawMessage   `json:"rawOutput,omitempty"`
	Meta       Meta              `json:"_meta,omitempty"`
}

// PlanEntry is one entry of an agent's plan.
type PlanEntry struct {
	Content  string `json:"content"`
	Priority string `json:"priority"`
	Status   string `json:"status"`
}

// SessionUpdate is the update carried by one session/update notification. Kind
// (the wire's "sessionUpdate") selects which fields apply:
//
//	user_message_chunk, agent_message_chunk, agent_thought_chunk  Content, MessageID
//	tool_call, tool_call_update                                   ToolCall
//	plan                                                          Entries
//	current_mode_update                                           CurrentModeID
//	config_option_update                                          ConfigOptions
//	session_info_update                                           Title, UpdatedAt
//	replay_complete                                               (none)
//
// A kind this package does not model keeps its whole object in Raw, which is
// then written back unchanged; set Raw to send such an update.
type SessionUpdate struct {
	Kind          string
	Content       *ContentBlock
	MessageID     string
	ToolCall      ToolCallUpdate
	Entries       []PlanEntry
	CurrentModeID string
	ConfigOptions []ConfigOption
	Title         string
	UpdatedAt     string
	Meta          Meta
	Raw           json.RawMessage
}

type wireUpdate struct {
	SessionUpdate string          `json:"sessionUpdate"`
	Content       json.RawMessage `json:"content,omitempty"`
	MessageID     string          `json:"messageId,omitempty"`
	ToolCallUpdate
	Entries       []PlanEntry    `json:"entries,omitempty"`
	CurrentModeID string         `json:"currentModeId,omitempty"`
	ConfigOptions []ConfigOption `json:"configOptions,omitempty"`
	Title         string         `json:"title,omitempty"`
	UpdatedAt     string         `json:"updatedAt,omitempty"`
}

// MarshalJSON implements json.Marshaler.
func (u SessionUpdate) MarshalJSON() ([]byte, error) {
	if len(u.Raw) > 0 {
		return u.Raw, nil
	}
	w := map[string]any{"sessionUpdate": u.Kind}
	if len(u.Meta) > 0 {
		w["_meta"] = u.Meta
	}
	switch u.Kind {
	case UpdateUserMessageChunk, UpdateAgentMessageChunk, UpdateAgentThoughtChunk:
		w["content"] = u.Content
		if u.MessageID != "" {
			w["messageId"] = u.MessageID
		}
	case UpdateToolCall, UpdateToolCallUpdate:
		b, err := json.Marshal(u.ToolCall)
		if err != nil {
			return nil, err
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(b, &fields); err != nil {
			return nil, err
		}
		for k, v := range fields {
			w[k] = v
		}
		// title is required on tool_call; ToolCallUpdate omits it when empty
		// because it is optional on tool_call_update.
		if u.Kind == UpdateToolCall {
			w["title"] = u.ToolCall.Title
		}
		if len(u.Meta) > 0 {
			w["_meta"] = u.Meta
		}
	case UpdatePlan:
		w["entries"] = orEmpty(u.Entries)
	case UpdateCurrentMode:
		w["currentModeId"] = u.CurrentModeID
	case UpdateConfigOptions:
		w["configOptions"] = orEmpty(u.ConfigOptions)
	case UpdateSessionInfo:
		if u.Title != "" {
			w["title"] = u.Title
		}
		if u.UpdatedAt != "" {
			w["updatedAt"] = u.UpdatedAt
		}
	}
	return json.Marshal(w)
}

// UnmarshalJSON implements json.Unmarshaler.
func (u *SessionUpdate) UnmarshalJSON(b []byte) error {
	var w wireUpdate
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	var meta struct {
		Meta Meta `json:"_meta"`
	}
	_ = json.Unmarshal(b, &meta)
	*u = SessionUpdate{Kind: w.SessionUpdate, Meta: meta.Meta}
	switch w.SessionUpdate {
	case UpdateUserMessageChunk, UpdateAgentMessageChunk, UpdateAgentThoughtChunk:
		var c ContentBlock
		if err := json.Unmarshal(w.Content, &c); err != nil {
			return err
		}
		u.Content, u.MessageID = &c, w.MessageID
	case UpdateToolCall, UpdateToolCallUpdate:
		u.ToolCall = w.ToolCallUpdate
		u.ToolCall.Meta = nil
		// wireUpdate's own Title (for session_info_update) is shallower than
		// the embedded ToolCallUpdate.Title, so encoding/json decodes "title"
		// there.
		u.ToolCall.Title = w.Title
		if len(w.Content) > 0 {
			if err := json.Unmarshal(w.Content, &u.ToolCall.Content); err != nil {
				return err
			}
		}
	case UpdatePlan:
		u.Entries = w.Entries
	case UpdateCurrentMode:
		u.CurrentModeID = w.CurrentModeID
	case UpdateConfigOptions:
		u.ConfigOptions = w.ConfigOptions
	case UpdateSessionInfo:
		u.Title, u.UpdatedAt = w.Title, w.UpdatedAt
	case UpdateReplayComplete:
	default:
		u.Raw = append(json.RawMessage(nil), b...)
	}
	return nil
}

// SessionNotification is the params of session/update.
type SessionNotification struct {
	SessionID string        `json:"sessionId"`
	Update    SessionUpdate `json:"update"`
	Meta      Meta          `json:"_meta,omitempty"`
}

// AgentText is an agent_message_chunk of text.
func AgentText(text string) SessionUpdate {
	c := TextBlock(text)
	return SessionUpdate{Kind: UpdateAgentMessageChunk, Content: &c}
}

// AgentThought is an agent_thought_chunk of text.
func AgentThought(text string) SessionUpdate {
	c := TextBlock(text)
	return SessionUpdate{Kind: UpdateAgentThoughtChunk, Content: &c}
}

// UserText is a user_message_chunk of text, as an agent replays history.
func UserText(text string) SessionUpdate {
	c := TextBlock(text)
	return SessionUpdate{Kind: UpdateUserMessageChunk, Content: &c}
}

// StartToolCall is a tool_call update announcing call.
func StartToolCall(call ToolCallUpdate) SessionUpdate {
	return SessionUpdate{Kind: UpdateToolCall, ToolCall: call}
}

// UpdateToolCallFields is a tool_call_update changing the fields call sets.
func UpdateToolCallFields(call ToolCallUpdate) SessionUpdate {
	return SessionUpdate{Kind: UpdateToolCallUpdate, ToolCall: call}
}

// Plan is a plan update.
func Plan(entries ...PlanEntry) SessionUpdate {
	return SessionUpdate{Kind: UpdatePlan, Entries: entries}
}

// CurrentMode is a current_mode_update.
func CurrentMode(modeID string) SessionUpdate {
	return SessionUpdate{Kind: UpdateCurrentMode, CurrentModeID: modeID}
}

// ConfigOptionsChanged is a config_option_update carrying every option.
func ConfigOptionsChanged(options []ConfigOption) SessionUpdate {
	return SessionUpdate{Kind: UpdateConfigOptions, ConfigOptions: options}
}

// TextToolContent is tool call content holding text.
func TextToolContent(text string) ToolCallContent {
	c := TextBlock(text)
	return ToolCallContent{Type: "content", Content: &c}
}
