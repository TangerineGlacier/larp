package contract

// Per-type methods for the events declared in event.go. When adding an event, add its
// Type, isEvent, MarshalJSON, and eventFactories entry here.

// Type implements Event.
func (*AgentStart) Type() EventType { return EventAgentStart }

// Type implements Event.
func (*TurnStart) Type() EventType { return EventTurnStart }

// Type implements Event.
func (*MessageStart) Type() EventType { return EventMessageStart }

// Type implements Event.
func (*TextDelta) Type() EventType { return EventTextDelta }

// Type implements Event.
func (*ThinkingDelta) Type() EventType { return EventThinkingDelta }

// Type implements Event.
func (*ToolCallStart) Type() EventType { return EventToolCallStart }

// Type implements Event.
func (*ToolCallArgsDelta) Type() EventType { return EventToolCallArgsDelta }

// Type implements Event.
func (*ToolCallEnd) Type() EventType { return EventToolCallEnd }

// Type implements Event.
func (*MessageEnd) Type() EventType { return EventMessageEnd }

// Type implements Event.
func (*DecisionMade) Type() EventType { return EventDecision }

// Type implements Event.
func (*ApprovalRequested) Type() EventType { return EventApprovalRequest }

// Type implements Event.
func (*ApprovalResolved) Type() EventType { return EventApprovalResolved }

// Type implements Event.
func (*ToolExecutionStart) Type() EventType { return EventToolExecutionStart }

// Type implements Event.
func (*ToolExecutionUpdate) Type() EventType { return EventToolExecutionUpdate }

// Type implements Event.
func (*ToolExecutionEnd) Type() EventType { return EventToolExecutionEnd }

// Type implements Event.
func (*UsageReport) Type() EventType { return EventUsage }

// Type implements Event.
func (*TurnEnd) Type() EventType { return EventTurnEnd }

// Type implements Event.
func (*ProviderRetry) Type() EventType { return EventProviderRetry }

// Type implements Event.
func (*QueueUpdate) Type() EventType { return EventQueueUpdate }

// Type implements Event.
func (*CompactionStart) Type() EventType { return EventCompactionStart }

// Type implements Event.
func (*CompactionEnd) Type() EventType { return EventCompactionEnd }

// Type implements Event.
func (*ErrorEvent) Type() EventType { return EventError }

// Type implements Event.
func (*AgentEnd) Type() EventType { return EventAgentEnd }

func (*AgentStart) isEvent()          {}
func (*TurnStart) isEvent()           {}
func (*MessageStart) isEvent()        {}
func (*TextDelta) isEvent()           {}
func (*ThinkingDelta) isEvent()       {}
func (*ToolCallStart) isEvent()       {}
func (*ToolCallArgsDelta) isEvent()   {}
func (*ToolCallEnd) isEvent()         {}
func (*MessageEnd) isEvent()          {}
func (*ToolExecutionStart) isEvent()  {}
func (*ToolExecutionUpdate) isEvent() {}
func (*ToolExecutionEnd) isEvent()    {}
func (*UsageReport) isEvent()         {}
func (*TurnEnd) isEvent()             {}
func (*DecisionMade) isEvent()        {}
func (*ApprovalRequested) isEvent()   {}
func (*ApprovalResolved) isEvent()    {}
func (*ProviderRetry) isEvent()       {}
func (*QueueUpdate) isEvent()         {}
func (*CompactionStart) isEvent()     {}
func (*CompactionEnd) isEvent()       {}
func (*ErrorEvent) isEvent()          {}
func (*AgentEnd) isEvent()            {}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e AgentStart) MarshalJSON() ([]byte, error) {
	type plain AgentStart
	return marshalTagged("type", string(EventAgentStart), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e TurnStart) MarshalJSON() ([]byte, error) {
	type plain TurnStart
	return marshalTagged("type", string(EventTurnStart), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e MessageStart) MarshalJSON() ([]byte, error) {
	type plain MessageStart
	return marshalTagged("type", string(EventMessageStart), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e TextDelta) MarshalJSON() ([]byte, error) {
	type plain TextDelta
	return marshalTagged("type", string(EventTextDelta), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e ThinkingDelta) MarshalJSON() ([]byte, error) {
	type plain ThinkingDelta
	return marshalTagged("type", string(EventThinkingDelta), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e ToolCallStart) MarshalJSON() ([]byte, error) {
	type plain ToolCallStart
	return marshalTagged("type", string(EventToolCallStart), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e ToolCallArgsDelta) MarshalJSON() ([]byte, error) {
	type plain ToolCallArgsDelta
	return marshalTagged("type", string(EventToolCallArgsDelta), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e ToolCallEnd) MarshalJSON() ([]byte, error) {
	type plain ToolCallEnd
	return marshalTagged("type", string(EventToolCallEnd), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e MessageEnd) MarshalJSON() ([]byte, error) {
	type plain MessageEnd
	return marshalTagged("type", string(EventMessageEnd), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e DecisionMade) MarshalJSON() ([]byte, error) {
	type plain DecisionMade
	return marshalTagged("type", string(EventDecision), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e ApprovalRequested) MarshalJSON() ([]byte, error) {
	type plain ApprovalRequested
	return marshalTagged("type", string(EventApprovalRequest), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e ApprovalResolved) MarshalJSON() ([]byte, error) {
	type plain ApprovalResolved
	return marshalTagged("type", string(EventApprovalResolved), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e ToolExecutionStart) MarshalJSON() ([]byte, error) {
	type plain ToolExecutionStart
	return marshalTagged("type", string(EventToolExecutionStart), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e ToolExecutionUpdate) MarshalJSON() ([]byte, error) {
	type plain ToolExecutionUpdate
	return marshalTagged("type", string(EventToolExecutionUpdate), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e ToolExecutionEnd) MarshalJSON() ([]byte, error) {
	type plain ToolExecutionEnd
	return marshalTagged("type", string(EventToolExecutionEnd), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e UsageReport) MarshalJSON() ([]byte, error) {
	type plain UsageReport
	return marshalTagged("type", string(EventUsage), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e TurnEnd) MarshalJSON() ([]byte, error) {
	type plain TurnEnd
	return marshalTagged("type", string(EventTurnEnd), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e ProviderRetry) MarshalJSON() ([]byte, error) {
	type plain ProviderRetry
	return marshalTagged("type", string(EventProviderRetry), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e QueueUpdate) MarshalJSON() ([]byte, error) {
	type plain QueueUpdate
	return marshalTagged("type", string(EventQueueUpdate), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e CompactionStart) MarshalJSON() ([]byte, error) {
	type plain CompactionStart
	return marshalTagged("type", string(EventCompactionStart), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e CompactionEnd) MarshalJSON() ([]byte, error) {
	type plain CompactionEnd
	return marshalTagged("type", string(EventCompactionEnd), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e ErrorEvent) MarshalJSON() ([]byte, error) {
	type plain ErrorEvent
	return marshalTagged("type", string(EventError), plain(e))
}

// MarshalJSON encodes the event with its "type" discriminator first.
func (e AgentEnd) MarshalJSON() ([]byte, error) {
	type plain AgentEnd
	return marshalTagged("type", string(EventAgentEnd), plain(e))
}

var eventFactories = map[EventType]func() Event{
	EventAgentStart:          func() Event { return &AgentStart{} },
	EventTurnStart:           func() Event { return &TurnStart{} },
	EventMessageStart:        func() Event { return &MessageStart{} },
	EventTextDelta:           func() Event { return &TextDelta{} },
	EventThinkingDelta:       func() Event { return &ThinkingDelta{} },
	EventToolCallStart:       func() Event { return &ToolCallStart{} },
	EventToolCallArgsDelta:   func() Event { return &ToolCallArgsDelta{} },
	EventToolCallEnd:         func() Event { return &ToolCallEnd{} },
	EventMessageEnd:          func() Event { return &MessageEnd{} },
	EventToolExecutionStart:  func() Event { return &ToolExecutionStart{} },
	EventToolExecutionUpdate: func() Event { return &ToolExecutionUpdate{} },
	EventToolExecutionEnd:    func() Event { return &ToolExecutionEnd{} },
	EventUsage:               func() Event { return &UsageReport{} },
	EventTurnEnd:             func() Event { return &TurnEnd{} },
	EventDecision:            func() Event { return &DecisionMade{} },
	EventApprovalRequest:     func() Event { return &ApprovalRequested{} },
	EventApprovalResolved:    func() Event { return &ApprovalResolved{} },
	EventProviderRetry:       func() Event { return &ProviderRetry{} },
	EventQueueUpdate:         func() Event { return &QueueUpdate{} },
	EventCompactionStart:     func() Event { return &CompactionStart{} },
	EventCompactionEnd:       func() Event { return &CompactionEnd{} },
	EventError:               func() Event { return &ErrorEvent{} },
	EventAgentEnd:            func() Event { return &AgentEnd{} },
}
