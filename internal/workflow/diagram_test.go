// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"slices"
	"testing"
)

// TestDiagram checks the nodes and edges of a workflow with a gateway, a boundary event and
// a compensation task (task 26.4).
func TestDiagram(t *testing.T) {
	d, err := Parse("dia", []byte(`
title: Diagram
elements:
  - {id: start, type: startEvent, next: check}
  - id: check
    type: exclusiveGateway
    flows:
      - {when: 'input.x == 1', to: task}
      - {to: done, default: true}
  - {id: task, type: serviceTask, name: {en: Task, de: Aufgabe}, action: test.item.create, compensation: undo-task, next: done}
  - {id: oops, type: boundaryEvent, attached_to: task, event: error, error_code: conflict, next: undo}
  - {id: undo, type: intermediateThrowEvent, compensate: true, next: done}
  - {id: undo-task, type: serviceTask, action: test.item.delete}
  - {id: done, type: endEvent}
`))
	if err != nil {
		t.Fatal(err)
	}
	dia := d.Diagram()
	var ids []string
	for _, n := range dia.Nodes {
		ids = append(ids, n.ID)
	}
	if !slices.Equal(ids, []string{"start", "check", "task", "oops", "undo", "undo-task", "done"}) {
		t.Errorf("nodes %v", ids)
	}
	byID := func(id string) DiagramNode { return dia.Nodes[slices.Index(ids, id)] }
	if n := byID("task"); n.Action != "test.item.create" || n.Name.In("de") != "Aufgabe" {
		t.Errorf("task %+v", n)
	}
	if n := byID("oops"); n.AttachedTo != "task" || n.Event != EventError || n.ErrorCode != "conflict" {
		t.Errorf("boundary %+v", n)
	}
	if n := byID("undo-task"); n.CompensationOf != "task" {
		t.Errorf("compensation task %+v", n)
	}
	if !byID("undo").Compensate {
		t.Error("throw event without compensate")
	}
	want := []DiagramEdge{
		{From: "start", To: "check", Kind: EdgeFlow},
		{From: "check", To: "task", Kind: EdgeFlow, When: "input.x == 1"},
		{From: "check", To: "done", Kind: EdgeDefault},
		{From: "task", To: "done", Kind: EdgeFlow},
		{From: "task", To: "undo-task", Kind: EdgeCompensation},
		{From: "oops", To: "undo", Kind: EdgeFlow},
		{From: "undo", To: "done", Kind: EdgeFlow},
	}
	if !slices.Equal(dia.Edges, want) {
		t.Errorf("edges\n%+v\nwant\n%+v", dia.Edges, want)
	}
}
