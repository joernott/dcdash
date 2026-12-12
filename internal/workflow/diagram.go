// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

// Diagram is the structure of a workflow for the read-only diagram of the web interface
// (task 26.4, W6): its elements and the flows between them. The browser lays it out.
type Diagram struct {
	Nodes []DiagramNode `json:"nodes"`
	Edges []DiagramEdge `json:"edges"`
}

// DiagramNode is an element of the workflow, in the order of the file.
type DiagramNode struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Name Text   `json:"name,omitempty"`
	// Action of a service task, Workflow of a call activity.
	Action   string `json:"action,omitempty"`
	Workflow string `json:"workflow,omitempty"`
	// AttachedTo, Event and ErrorCode of a boundary event.
	AttachedTo string `json:"attachedTo,omitempty"`
	Event      string `json:"event,omitempty"`
	ErrorCode  string `json:"errorCode,omitempty"`
	// Compensate marks a compensation throw event; CompensationOf the task that a
	// compensation task undoes.
	Compensate     bool   `json:"compensate,omitempty"`
	CompensationOf string `json:"compensationOf,omitempty"`
}

// Kinds of diagram edges.
const (
	EdgeFlow         = "flow"         // next of an element, or a flow of an exclusive gateway
	EdgeDefault      = "default"      // the default flow of an exclusive gateway
	EdgeCompensation = "compensation" // a task to the compensation task that undoes it
)

// DiagramEdge is a flow between two elements.
type DiagramEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
	// When is the condition of a flow of an exclusive gateway.
	When string `json:"when,omitempty"`
}

// Diagram returns the diagram of the workflow.
func (d *Definition) Diagram() Diagram {
	out := Diagram{Nodes: make([]DiagramNode, 0, len(d.Elements)), Edges: []DiagramEdge{}}
	undoes := map[string]string{}
	for _, el := range d.Elements {
		if el.Compensation != "" {
			undoes[el.Compensation] = el.ID
		}
	}
	for _, el := range d.Elements {
		out.Nodes = append(out.Nodes, DiagramNode{ID: el.ID, Type: el.Type, Name: el.Name, Action: el.Action, Workflow: el.Workflow,
			AttachedTo: el.AttachedTo, Event: el.Event, ErrorCode: el.ErrorCode, Compensate: el.Compensate,
			CompensationOf: undoes[el.ID]})
		for _, to := range el.Next {
			out.Edges = append(out.Edges, DiagramEdge{From: el.ID, To: to, Kind: EdgeFlow})
		}
		for _, f := range el.Flows {
			kind := EdgeFlow
			if f.Default {
				kind = EdgeDefault
			}
			out.Edges = append(out.Edges, DiagramEdge{From: el.ID, To: f.To, Kind: kind, When: f.When})
		}
		if el.Compensation != "" {
			out.Edges = append(out.Edges, DiagramEdge{From: el.ID, To: el.Compensation, Kind: EdgeCompensation})
		}
	}
	return out
}
